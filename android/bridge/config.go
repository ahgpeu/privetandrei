// SPDX-License-Identifier: MIT

package bridge

// The app's full backup, read the way tools/vk-turn-proxy-console reads it
// (config.go, uapi.go there). shortcut: a copy of the console's reading, since
// the console is package main; move both onto one shared package when either
// grows a new key.

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/cacggghp/vk-turn-proxy/pkg/proxy"
)

type backupFile struct {
	Version  int            `json:"version"`
	Settings backupSettings `json:"settings"`
}

type backupSettings struct {
	VKLink             string         `json:"vkLink"`
	VKOff              bool           `json:"vkOff"`
	DIONOff            bool           `json:"dionOff"`
	Servers            []backupServer `json:"servers"`
	UplinkPaceKiB      *int           `json:"uplinkPaceKiB"`
	TunnelMTU          *int           `json:"tunnelMTU"`
	ForceLegacyCaptcha *bool          `json:"forceLegacyCaptcha"`
	backupServer                      // the single-server fields of backups made before servers existed
}

type backupServer struct {
	ServerName              string  `json:"serverName"`
	PrivateKey              *string `json:"privateKey"`
	PeerPublicKey           *string `json:"peerPublicKey"`
	PresharedKey            *string `json:"presharedKey"`
	TunnelAddress           *string `json:"tunnelAddress"`
	PeerAddress             *string `json:"peerAddress"`
	DNSServers              *string `json:"dnsServers"`
	NumConnections          *int    `json:"numConnections"`
	DIONLink                *string `json:"dionLink"` // this server's room
	HomeCall                *string `json:"homeCall"` // the server is a PC at home, met in this call (pkg/proxy/home.go)
	DIONConnections         *int    `json:"dionConnections"`
	CredPoolCooldownSeconds *int    `json:"credPoolCooldownSeconds"`
	TurnServerOverride      *string `json:"turnServerOverride"`
	UseUDP                  *bool   `json:"useUDP"`
	UseSrtp                 *bool   `json:"useSrtp"`
	UseWrap                 *bool   `json:"useWrap"`
	UseWrapA                *bool   `json:"useWrapA"`
	UseWrapS                *bool   `json:"useWrapS"`
	UseCsqtt                *bool   `json:"useCsqtt"`
	WrapAPassword           *string `json:"wrapAPassword"` // WRAP-A: the server's password; it mints the WireGuard keys itself (GETCONF)
	DeviceID                *string `json:"deviceID"`      // WRAP-A: the identity GETCONF binds; absent = this install's own
}

func or[T any](p *T, d T) T {
	if p == nil {
		return d
	}
	return *p
}

// mode is the app's label for the server's transport (ServerProfile.modeLabel).
func (b backupServer) mode() string {
	switch {
	case or(b.UseCsqtt, false):
		return "csqtt"
	case or(b.UseWrapS, false):
		return "SRTP-WRAP-S"
	case or(b.UseWrapA, false):
		return "SRTP-WRAP-A"
	case or(b.UseSrtp, true):
		if or(b.UseWrap, false) {
			return "SRTP+WRAP"
		}
		return "SRTP"
	case or(b.UseWrap, false):
		return "SRTP+WRAP"
	}
	return "Legacy (DTLS+WG)"
}

func parseBackup(raw string) (*backupFile, error) {
	var b backupFile
	if err := json.Unmarshal([]byte(raw), &b); err != nil {
		return nil, fmt.Errorf("это не бэкап приложения: %v", err)
	}
	if b.Version != 1 {
		return nil, fmt.Errorf("бэкап версии %d, эта сборка читает версию 1", b.Version)
	}
	return &b, nil
}

func (b *backupFile) servers() []backupServer {
	out := b.Settings.Servers
	if len(out) == 0 && b.Settings.PrivateKey != nil {
		legacy := b.Settings.backupServer
		legacy.ServerName = "Server1"
		out = []backupServer{legacy}
	}
	return out
}

// settings is what a start runs with.
type settings struct {
	ServerName                              string
	PrivateKey, PeerPublicKey, PresharedKey string
	TunnelAddress, PeerAddress              string
	DNSServers                              []string
	NumConns                                int
	DIONConns                               int
	CredPoolCooldown                        time.Duration
	TurnServers                             []string
	UseUDP                                  bool
	VKLinks                                 []string // PrepareCalls; [0] is the one minted from; none = VK is off, or has no call for now
	DIONOn                                  bool
	DIONLink                                string // the room the settings link gave
	HomeCall                                string
	dionRoom                                string // the room to use: the server's own word goes first (pkg/proxy/room.go); "" = none is known, or DION is off
	UplinkPaceKiB                           int
	MTU                                     int
	MTUExplicit                             bool // the user set it: it outranks a WRAP-A server's
	ForceLegacyCaptcha                      bool
	UseWrapA                                bool
	WrapAPassword, DeviceID                 string
}

// carried reports the modes this build connects in.
func carried(mode string) bool { return mode == "SRTP" || mode == "SRTP-WRAP-A" }

// selectSettings picks the named server (the first SRTP one when name is
// empty) and applies the app's defaults (ServerProfile.swift).
func (b *backupFile) selectSettings(name, roomDir string) (settings, error) {
	list := b.servers()
	if len(list) == 0 {
		return settings{}, errors.New("серверов нет: добавьте сервер в настройках")
	}
	idx := -1
	for i, s := range list {
		if (name == "" && carried(s.mode())) || (name != "" && s.ServerName == name) {
			idx = i
			break
		}
	}
	if idx < 0 {
		return settings{}, fmt.Errorf("сервера %q (SRTP или WRAP-A) нет", name)
	}
	s := list[idx]
	if m := s.mode(); !carried(m) {
		return settings{}, fmt.Errorf("сервер %q в режиме %s; эта сборка умеет только SRTP и WRAP-A", s.ServerName, m)
	}
	st := settings{
		ServerName:         s.ServerName,
		PrivateKey:         strings.TrimSpace(or(s.PrivateKey, "")),
		PeerPublicKey:      strings.TrimSpace(or(s.PeerPublicKey, "")),
		PresharedKey:       strings.TrimSpace(or(s.PresharedKey, "")),
		TunnelAddress:      strings.TrimSpace(or(s.TunnelAddress, "192.168.102.3/24")),
		HomeCall:           strings.TrimSpace(or(s.HomeCall, "")),
		PeerAddress:        strings.TrimSpace(or(s.PeerAddress, "")),
		DNSServers:         splitDNS(or(s.DNSServers, "1.1.1.1")),
		NumConns:           or(s.NumConnections, vkConns),
		DIONConns:          or(s.DIONConnections, dionConns),
		CredPoolCooldown:   time.Duration(or(s.CredPoolCooldownSeconds, 150)) * time.Second,
		UseUDP:             or(s.UseUDP, false),
		VKLinks:            splitLinks(b.Settings.VKLink),
		UplinkPaceKiB:      or(b.Settings.UplinkPaceKiB, 0),
		MTU:                resolveMTU(or(b.Settings.TunnelMTU, 0)),
		MTUExplicit:        or(b.Settings.TunnelMTU, 0) != 0,
		ForceLegacyCaptcha: or(b.Settings.ForceLegacyCaptcha, false),
		UseWrapA:           s.mode() == "SRTP-WRAP-A",
		WrapAPassword:      or(s.WrapAPassword, ""),
		DeviceID:           strings.TrimSpace(or(s.DeviceID, "")),
	}
	if list, err := proxy.ParseTURNServers(or(s.TurnServerOverride, "")); err == nil {
		st.TurnServers = list
	}
	if b.Settings.VKOff {
		st.VKLinks = nil
	}
	none := true
	if st.DIONOn = !b.Settings.DIONOff && !st.UseWrapA; st.DIONOn {
		st.DIONLink, _ = roomLink(or(s.DIONLink, ""))
		st.dionRoom, none = serversRoom(roomDir, st.PeerAddress, st.DIONLink)
	}
	if b.Settings.VKOff && st.dionRoom == "" {
		return st, fmt.Errorf("сервер %q: %w", st.ServerName, needsVK(none))
	}
	return st, st.validate()
}

func (st settings) vkLink() string {
	if len(st.VKLinks) == 0 {
		return ""
	}
	return st.VKLinks[0]
}

// resolveMTU is TunnelMTU.swift: 0 is automatic = 1280, else 1000…1400.
func resolveMTU(stored int) int {
	if stored == 0 {
		return 1280
	}
	return min(max(stored, 1000), 1400)
}

func splitLinks(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func splitDNS(s string) []string {
	var out []string
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
		if net.ParseIP(f) != nil {
			out = append(out, f)
		}
	}
	return out
}

// validate names the field, never its value: the keys are secrets.
func (st settings) validate() error {
	if st.UseWrapA {
		if st.WrapAPassword == "" {
			return fmt.Errorf("сервер %q: для WRAP-A нужен пароль сервера (password)", st.ServerName)
		}
		return st.validateCommon()
	}
	for _, k := range []struct{ name, v string }{{"privateKey", st.PrivateKey}, {"peerPublicKey", st.PeerPublicKey}} {
		if _, err := keyHex(k.v); err != nil {
			return fmt.Errorf("server %q: %s %v", st.ServerName, k.name, err)
		}
	}
	if st.PresharedKey != "" {
		if _, err := keyHex(st.PresharedKey); err != nil {
			return fmt.Errorf("server %q: presharedKey %v", st.ServerName, err)
		}
	}
	if ip, _, err := net.ParseCIDR(st.TunnelAddress); err != nil || ip.To4() == nil {
		return fmt.Errorf("сервер %q: адрес в туннеле — не IPv4 с маской", st.ServerName)
	}
	return st.validateCommon()
}

// validateCommon is what every mode needs: the server, the count, a call link.
func (st settings) validateCommon() error {
	if _, _, err := net.SplitHostPort(st.PeerAddress); err != nil || strings.ContainsAny(st.PeerAddress, "\n\r=") {
		return fmt.Errorf("сервер %q: адрес сервера — не адрес:порт", st.ServerName)
	}
	if st.DIONOn && (st.DIONConns < 1 || st.DIONConns > proxy.DIONMaxConns) {
		return fmt.Errorf("соединений через DION %d: допустимо от 1 до %d", st.DIONConns, proxy.DIONMaxConns)
	}
	if st.NumConns < 1 || st.NumConns > 120 {
		return fmt.Errorf("соединений %d: допустимо от 1 до 120", st.NumConns)
	}
	if len(st.VKLinks) == 0 && st.dionRoom == "" {
		return errors.New("звонок не подготовлен (call link): переподключитесь")
	}
	return nil
}

// poolSize is the console's (1 + reserve) × ceil(N/10) identities, reserve 1.
func poolSize(conns int) int { return 2 * ((conns + 9) / 10) }

// uapi is the console's uapiConfig: hex keys, the one peer taking everything.
func (st settings) uapi(keepalive int) string {
	priv, _ := keyHex(st.PrivateKey) // validate has checked all three
	pub, _ := keyHex(st.PeerPublicKey)
	lines := []string{
		"private_key=" + priv,
		"replace_peers=true",
		"public_key=" + pub,
		"endpoint=" + st.PeerAddress,
		fmt.Sprintf("persistent_keepalive_interval=%d", keepalive),
		"allowed_ip=0.0.0.0/0",
	}
	if st.PresharedKey != "" {
		psk, _ := keyHex(st.PresharedKey)
		lines = append(lines, "preshared_key="+psk)
	}
	return strings.Join(lines, "\n")
}

func keyHex(b64 string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil {
		return "", errors.New("не base64")
	}
	if len(raw) != 32 {
		return "", fmt.Errorf("%d байт вместо 32", len(raw))
	}
	return hex.EncodeToString(raw), nil
}
