// SPDX-License-Identifier: MIT

package bridge

// The server editor's side (ServerEditView.swift): read one server with the
// app's defaults applied, save it back into the backup (a new one, or an edit
// that keeps every key the editor does not show), and the client key pair a
// new device needs — the private key stays here, its public key goes into the
// server's [Peer] (quick_link.py -gen-peer-key).

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"

	"golang.org/x/crypto/curve25519"

	"github.com/cacggghp/vk-turn-proxy/pkg/proxy"
)

// GenerateKey returns a fresh WireGuard private key, base64 (`wg genkey`).
func GenerateKey() (string, error) {
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return "", err
	}
	k[0] &= 248 // the X25519 clamp, as wg genkey stores it
	k[31] = k[31]&127 | 64
	return base64.StdEncoding.EncodeToString(k), nil
}

// PublicKey derives the public key of a base64 private key (`wg pubkey`).
func PublicKey(privB64 string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(privB64))
	if err != nil || len(raw) != 32 {
		return "", errors.New("закрытый ключ — не 32 байта в base64")
	}
	pub, err := curve25519.X25519(raw, curve25519.Basepoint)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(pub), nil
}

// editorFields are what the editor shows and saves.
type editorFields struct {
	ServerName         string `json:"serverName"`
	PeerAddress        string `json:"peerAddress"`
	PrivateKey         string `json:"privateKey"`
	PeerPublicKey      string `json:"peerPublicKey"`
	PresharedKey       string `json:"presharedKey"`
	TunnelAddress      string `json:"tunnelAddress"`
	DNSServers         string `json:"dnsServers"`
	NumConnections     int    `json:"numConnections"`
	TurnServerOverride string `json:"turnServerOverride"`
	UseUDP             bool   `json:"useUDP"`
	UseWrapA           bool   `json:"useWrapA"`      // the server mints the WireGuard side itself
	WrapAPassword      string `json:"wrapAPassword"` // WRAP-A only
	DIONLink           string `json:"dionLink"`      // a new DION room; "" keeps the one there is, which is never shown
	DIONSet            bool   `json:"dionSet"`       // there is one
}

// GetServer returns the named server's editor fields as JSON with the app's
// defaults applied; an unknown or empty name gives a new server's defaults.
func GetServer(backupJSON, name string) (string, error) {
	f := editorFields{TunnelAddress: "192.168.102.3/24", DNSServers: "1.1.1.1", NumConnections: 30}
	if strings.TrimSpace(backupJSON) != "" && name != "" {
		b, err := parseBackup(backupJSON)
		if err != nil {
			return "", err
		}
		for _, s := range b.servers() {
			if s.ServerName == name {
				f = editorFields{
					ServerName: s.ServerName, PeerAddress: or(s.PeerAddress, ""),
					PrivateKey: or(s.PrivateKey, ""), PeerPublicKey: or(s.PeerPublicKey, ""), PresharedKey: or(s.PresharedKey, ""),
					TunnelAddress: or(s.TunnelAddress, f.TunnelAddress), DNSServers: or(s.DNSServers, f.DNSServers),
					NumConnections: or(s.NumConnections, f.NumConnections), TurnServerOverride: or(s.TurnServerOverride, ""),
					UseUDP:   or(s.UseUDP, false),
					UseWrapA: s.mode() == "SRTP-WRAP-A", WrapAPassword: or(s.WrapAPassword, ""),
					DIONSet: or(s.DIONLink, "") != "",
				}
			}
		}
	}
	raw, _ := json.Marshal(f)
	return string(raw), nil
}

// SaveServer writes the editor's fields (JSON) into the backup: over the
// server named original, or as a new SRTP server when original is "". The
// fields are checked first and a refusal names the field, never a key.
// Returns {"backup","summary"} as JSON.
func SaveServer(backupJSON, original, fieldsJSON string) (string, error) {
	var f editorFields
	if err := json.Unmarshal([]byte(fieldsJSON), &f); err != nil {
		return "", err
	}
	for _, p := range []*string{&f.ServerName, &f.PeerAddress, &f.PrivateKey, &f.PeerPublicKey, &f.PresharedKey, &f.TunnelAddress, &f.TurnServerOverride, &f.WrapAPassword, &f.DIONLink} {
		*p = strings.TrimSpace(stripControl(*p))
	}
	f.DNSServers = strings.TrimSpace(stripControl(f.DNSServers))
	if err := f.check(); err != nil {
		return "", err
	}
	doc, settings, err := openBackup(backupJSON)
	if err != nil {
		return "", err
	}
	list, _ := settings["servers"].([]any)
	if len(list) == 0 && original != "" && settings["privateKey"] != nil { // a pre-servers backup: its one server becomes a real entry
		legacy := map[string]any{"serverName": "Server1"}
		for _, k := range []string{"privateKey", "peerPublicKey", "presharedKey", "tunnelAddress", "peerAddress", "dnsServers", "numConnections", "credPoolCooldownSeconds", "turnServerOverride", "useUDP", "useSrtp", "useWrap", "useWrapA", "useWrapS", "useCsqtt"} {
			if v, ok := settings[k]; ok {
				legacy[k] = v
			}
		}
		list = []any{legacy}
	}
	var srv map[string]any
	for _, s := range list {
		m, _ := s.(map[string]any)
		if m == nil {
			continue
		}
		name := fmt.Sprint(m["serverName"])
		if original != "" && name == original {
			srv = m
		} else if name == f.ServerName {
			return "", fmt.Errorf("сервер с именем %q уже есть", f.ServerName)
		}
	}
	verb := "Сохранён"
	if srv == nil {
		if original != "" {
			return "", fmt.Errorf("сервера %q в бэкапе больше нет", original)
		}
		srv = map[string]any{}
		list = append(list, srv)
		verb = "Добавлен"
	}
	raw, _ := json.Marshal(f)
	var fields map[string]any
	_ = json.Unmarshal(raw, &fields)
	delete(fields, "dionSet")
	delete(fields, "dionLink")
	if f.DIONLink != "" {
		fields["dionLink"], _ = roomLink(f.DIONLink) // check has read it
	}
	for k, v := range fields {
		srv[k] = v
	}
	// the mode is the editor's choice: the other transports switched off, as the iOS editor's picker does
	srv["useSrtp"], srv["useWrap"], srv["useWrapS"], srv["useCsqtt"] = !f.UseWrapA, false, false, false
	if f.UseWrapA { // the server's own keys arrive by GETCONF; a stale pair would only mislead
		for _, k := range []string{"privateKey", "peerPublicKey", "presharedKey"} {
			delete(srv, k)
		}
	} else {
		delete(srv, "wrapAPassword")
		if f.PresharedKey == "" {
			delete(srv, "presharedKey")
		}
	}
	settings["servers"] = list
	return edited(doc, fmt.Sprintf("%s сервер %q.", verb, f.ServerName))
}

// problem is one field's complaint, keyed by the editor's field name.
type problem struct{ Field, Message string }

// problems lists what is wrong with the fields, in the editor's order; the
// messages never carry a key.
func (f editorFields) problems() []problem {
	var out []problem
	add := func(field, msg string) { out = append(out, problem{field, msg}) }
	if f.ServerName == "" {
		add("serverName", "нужно имя сервера")
	}
	if host, port, err := net.SplitHostPort(f.PeerAddress); err != nil || host == "" || port == "" || strings.ContainsAny(f.PeerAddress, "=") {
		add("peerAddress", "в виде адрес:порт, например 203.0.113.5:56000")
	} else if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		add("peerAddress", "порт — число от 1 до 65535")
	}
	if f.UseWrapA {
		if f.WrapAPassword == "" {
			add("wrapAPassword", "нужен пароль сервера: из него получается ключ маскировки, им же сервер проверяет телефон")
		}
	} else {
		for _, k := range []struct{ field, name, v string }{{"privateKey", "закрытый ключ клиента", f.PrivateKey}, {"peerPublicKey", "открытый ключ сервера", f.PeerPublicKey}} {
			if _, err := keyHex(k.v); err != nil {
				add(k.field, fmt.Sprintf("%s: %v", k.name, err))
			}
		}
		if f.PresharedKey != "" {
			if _, err := keyHex(f.PresharedKey); err != nil {
				add("presharedKey", fmt.Sprintf("общий ключ (PSK): %v", err))
			}
		}
		if ip, _, err := net.ParseCIDR(f.TunnelAddress); err != nil || ip.To4() == nil {
			add("tunnelAddress", "IPv4 с маской, например 10.66.66.3/24")
		}
		if _, err := roomLink(f.DIONLink); f.DIONLink != "" && err != nil {
			add("dionLink", err.Error())
		}
		if len(splitDNS(f.DNSServers)) == 0 {
			add("dnsServers", "нужен хотя бы один DNS-сервер (IP-адрес)")
		}
	}
	if f.NumConnections < 1 || f.NumConnections > 120 {
		add("numConnections", "от 1 до 120")
	}
	if f.TurnServerOverride != "" {
		if _, err := proxy.ParseTURNServers(f.TurnServerOverride); err != nil {
			add("turnServerOverride", fmt.Sprintf("не список host:port: %v", err))
		}
	}
	return out
}

func (f editorFields) check() error {
	if p := f.problems(); len(p) > 0 {
		return errors.New(p[0].Message)
	}
	return nil
}

// CheckServer returns the editor's fields' problems as JSON {"field":"message"},
// {} when they would save — the editor shows them under the fields as they are typed.
func CheckServer(fieldsJSON string) (string, error) {
	var f editorFields
	if err := json.Unmarshal([]byte(fieldsJSON), &f); err != nil {
		return "", err
	}
	for _, p := range []*string{&f.ServerName, &f.PeerAddress, &f.PrivateKey, &f.PeerPublicKey, &f.PresharedKey, &f.TunnelAddress, &f.TurnServerOverride, &f.WrapAPassword, &f.DIONLink} {
		*p = strings.TrimSpace(*p)
	}
	m := map[string]string{}
	for _, p := range f.problems() {
		if _, ok := m[p.Field]; !ok {
			m[p.Field] = p.Message
		}
	}
	raw, _ := json.Marshal(m)
	return string(raw), nil
}

// DeleteServer removes the named server from the backup, keeping every other
// key. Returns {"backup","summary"} as JSON.
func DeleteServer(backupJSON, name string) (string, error) {
	doc, settings, err := openBackup(backupJSON)
	if err != nil {
		return "", err
	}
	list, _ := settings["servers"].([]any)
	kept := make([]any, 0, len(list))
	for _, s := range list {
		if m, ok := s.(map[string]any); ok && fmt.Sprint(m["serverName"]) == name {
			continue
		}
		kept = append(kept, s)
	}
	if len(kept) == len(list) {
		return "", fmt.Errorf("сервера %q в списке нет", name)
	}
	settings["servers"] = kept
	return edited(doc, fmt.Sprintf("Сервер %q удалён.", name))
}
