// SPDX-License-Identifier: MIT

package bridge

// The links, applied to the stored backup: a `privetandrei://import?
// data=<base64 JSON>` envelope {version, type, settings} whose type alone says
// what it is (CallListLink.swift): "connection" adds a named server
// (BackupManager.applyConnectionLink). "calls" is refused and a connection's
// vkLink/vkAuth are ignored: this app makes its own calls (calls.go). The
// backup is edited as a generic map so every key this build does not know
// survives the edit.

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"strings"
)

// edited is what an edit returns to the app: the new backup to store and the
// line to show.
func edited(doc map[string]any, summary string) (string, error) {
	raw, err := json.Marshal(doc)
	if err != nil {
		return "", err
	}
	out, _ := json.Marshal(map[string]string{"backup": string(raw), "summary": summary})
	return string(out), nil
}

// openBackup reads the stored backup as a map; "" starts an empty one, so a
// connection link can set up a device that has no backup to import.
func openBackup(backupJSON string) (doc, settings map[string]any, err error) {
	if strings.TrimSpace(backupJSON) == "" {
		backupJSON = `{"version":1,"type":"full","settings":{}}`
	}
	if _, err := parseBackup(backupJSON); err != nil { // the version rule, once
		return nil, nil, err
	}
	if err := json.Unmarshal([]byte(backupJSON), &doc); err != nil {
		return nil, nil, err
	}
	settings, _ = doc["settings"].(map[string]any)
	if settings == nil {
		settings = map[string]any{}
		doc["settings"] = settings
	}
	return doc, settings, nil
}

// ApplyLink applies a privetandrei:// link (or its bare base64) to the backup:
// "connection" adds a server, or renews the one it is about. Returns {"backup","summary"} as JSON.
func ApplyLink(backupJSON, link string) (string, error) {
	if s := strings.TrimSpace(link); strings.HasPrefix(strings.ToLower(s), "https://dion.vc/") {
		return "", errors.New("это ссылка на комнату DION, а нужна ссылка для подключения к серверу. Комнату приложение получает от сервера само")
	}
	payload, err := linkPayload(link)
	if err != nil {
		return "", err
	}
	var env struct {
		Version  int             `json:"version"`
		Type     string          `json:"type"`
		Settings json.RawMessage `json:"settings"`
	}
	if err := json.Unmarshal(payload, &env); err != nil {
		return "", fmt.Errorf("ссылка не читается: %v", err)
	}
	if env.Version != 1 {
		return "", fmt.Errorf("версия ссылки %d не поддерживается", env.Version)
	}
	doc, settings, err := openBackup(backupJSON)
	if err != nil {
		return "", err
	}
	var ls map[string]any
	if err := json.Unmarshal(env.Settings, &ls); err != nil || ls == nil {
		return "", errors.New("в ссылке нет settings")
	}
	switch env.Type {
	case "calls":
		return "", errors.New("это ссылка со звонками, она больше не нужна: приложение само готовит подключение. Нужна ссылка с сервером")
	case "connection":
		return addServer(doc, settings, ls)
	}
	shown := strings.Map(func(r rune) rune {
		if r < 0x80 && (r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return r
		}
		return -1
	}, env.Type)
	if len(shown) > 24 {
		shown = shown[:24]
	}
	return "", fmt.Errorf("неизвестный тип ссылки %q (известны connection и calls)", shown)
}

// addServer is BackupManager.applyConnectionLink: everything but the global
// call list and login switch becomes a new named server. Free-form strings lose their control characters, as on iOS: they
// end up in UAPI lines and log lines.
func addServer(doc, settings, ls map[string]any) (string, error) {
	peer, _ := ls["peerAddress"].(string)
	if strings.TrimSpace(peer) == "" {
		return "", errors.New("в ссылке подключения нет адреса сервера (peerAddress)")
	}
	srv := map[string]any{}
	for k, v := range ls {
		switch k {
		case "vkLink", "vkAuth", "dionLink", "serverName", "deviceID", "csqttDeviceID", "awgWireParametersIgnored", "wgConfUnreadable":
			continue
		}
		if s, ok := v.(string); ok {
			v = stripControl(s)
		}
		srv[k] = v
	}
	room := ""
	if l, _ := ls["dionLink"].(string); l != "" { // the server's owner gives the room with it
		if own, err := roomLink(l); err == nil {
			srv["dionLink"] = own
			room = " Второй путь, через DION, тоже настроен."
		}
	}
	list, _ := settings["servers"].([]any)
	taken := map[string]bool{}
	for _, s := range list {
		if m, ok := s.(map[string]any); ok {
			if k, _ := srv["privateKey"].(string); k != "" && m["privateKey"] == k && (m["peerAddress"] == srv["peerAddress"] || srv["homeCall"] != nil) { // the same link given again, say with a room now
				delete(srv, "numConnections") // the user's own choice by now
				maps.Copy(m, srv)
				return edited(doc, fmt.Sprintf("Сервер %q обновлён, заработает со следующего подключения.", m["serverName"])+room)
			}
			taken[fmt.Sprint(m["serverName"])] = true
		}
	}
	name, _ := ls["serverName"].(string)
	name = strings.TrimSpace(stripControl(name))
	if name == "" {
		for i := len(list) + 1; ; i++ {
			if name = fmt.Sprintf("Server%d", i); !taken[name] {
				break
			}
		}
	}
	for base, i := name, 2; taken[name]; i++ { // ServerStore's " 2" for a collision
		name = fmt.Sprintf("%s %d", base, i)
	}
	srv["serverName"] = name
	settings["servers"] = append(list, srv)
	b := backupServer{}
	raw, _ := json.Marshal(srv)
	_ = json.Unmarshal(raw, &b)
	summary := fmt.Sprintf("Добавлен сервер %q (%s).", name, b.mode())
	if !carried(b.mode()) {
		summary += " Эта сборка подключается только в режимах SRTP и SRTP-WRAP-A."
	}
	return edited(doc, summary+room)
}

func stripControl(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
}

// linkPayload is BackupManager.parseConnectionLinkString for this build's
// schemes: privetandrei://import?data=… or the iOS app's vkturnproxy://
// (links given out before the rename), also without the "//", or the bare
// base64, standard or URL-safe, padded or not.
func linkPayload(link string) ([]byte, error) {
	s := strings.TrimSpace(link)
	if i := strings.Index(s, "://"); i > 0 || strings.HasPrefix(strings.ToLower(s), "privetandrei:") || strings.HasPrefix(strings.ToLower(s), "vkturnproxy:") {
		u, err := url.Parse(s)
		if err != nil {
			return nil, fmt.Errorf("ссылка не читается: %v", err)
		}
		switch strings.ToLower(u.Scheme) {
		case "privetandrei", "vkturnproxy":
		case "wdtt", "freeturn", "csqtt":
			return nil, fmt.Errorf("ссылки %s:// — для режимов WRAP-A, WRAP-S и csqtt, эта сборка их не поддерживает", strings.ToLower(u.Scheme))
		default:
			return nil, fmt.Errorf("схема %q не поддерживается, нужна privetandrei:// или vkturnproxy://", u.Scheme)
		}
		if u.Host != "" && !strings.EqualFold(u.Host, "import") {
			return nil, fmt.Errorf("в ссылке должен быть import, а не %q", u.Host)
		}
		s = ""
		for _, kv := range strings.Split(u.RawQuery, "&") { // not u.Query(): it reads a base64 "+" as a space
			if v, ok := strings.CutPrefix(kv, "data="); ok {
				s, _ = url.PathUnescape(v)
			}
		}
		if s == "" {
			return nil, errors.New("в ссылке нет параметра data")
		}
	}
	s = strings.NewReplacer("-", "+", "_", "/").Replace(strings.TrimRight(s, "="))
	raw, err := base64.RawStdEncoding.DecodeString(s)
	if err != nil {
		return nil, errors.New("в ссылке испорченный base64")
	}
	return raw, nil
}
