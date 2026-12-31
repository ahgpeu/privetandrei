// SPDX-License-Identifier: MIT

package bridge

// The two ways to the server, both on by default and used at once: VK's calls,
// and a DION room (pkg/proxy/dion.go). In the backup's settings: "vkOff" and
// "dionOff". The room is the server's: it names it to the apps that connect, and
// they keep it (pkg/proxy/room.go) in roomDir, the same directory in every call
// here; until then there may be one from the settings link, the server's
// "dionLink". The room never goes to the screen or the log.

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/cacggghp/vk-turn-proxy/pkg/proxy"
)

// The connections of a server that does not say how many it wants.
const vkConns, dionConns = 30, 8

// Transports returns {"vk":bool,"dion":bool,"room":bool,"vkConns":n,"dionConns":n}
// as JSON: the two switches, "room":false when the named server has no DION,
// and how many connections it opens over each.
func Transports(backupJSON, server, roomDir string) (string, error) {
	_, settings, err := openBackup(backupJSON)
	if err != nil {
		return "", err
	}
	srv := serverNamed(settings, server)
	vk, dion, _, none := transports(settings, srv, roomDir)
	conns := func(key string, usual int) int {
		if n, ok := srv[key].(float64); ok {
			return int(n)
		}
		return usual
	}
	raw, _ := json.Marshal(map[string]any{"vk": vk, "dion": dion, "room": !none, "vkConns": conns("numConnections", vkConns), "dionConns": conns("dionConnections", dionConns)})
	return string(raw), nil
}

// transports: the switches, the server's room as far as it is known, and
// whether it is known that there is none.
func transports(settings, srv map[string]any, roomDir string) (vk, dion bool, room string, none bool) {
	vkOff, _ := settings["vkOff"].(bool)
	dionOff, _ := settings["dionOff"].(bool)
	link, _ := srv["dionLink"].(string)
	link, _ = roomLink(link)
	peer, _ := srv["peerAddress"].(string)
	if wrapA, _ := srv["useWrapA"].(bool); wrapA { // such a server knows VK's way alone
		none = true
	} else {
		room, none = serversRoom(roomDir, peer, link)
	}
	return !vkOff, !dionOff, room, none
}

func serversRoom(roomDir, peer, given string) (room string, none bool) {
	room, said := proxy.ServersDIONRoom(roomDir, strings.TrimSpace(peer), given)
	return room, said && room == ""
}

// needsVK is why DION alone will not do.
func needsVK(none bool) error {
	if none {
		return errors.New("сервер не настроен под DION, без VK он недоступен: оставьте VK включённым")
	}
	return errors.New("приложение ещё не получило от сервера настройку DION: включите VK и подключитесь один раз")
}

// SetTransport switches "vk" or "dion" ("on"/"off"); the last one that works
// with the named server stays. Returns {"backup","summary"} as JSON.
func SetTransport(backupJSON, server, name, state, roomDir string) (string, error) {
	doc, settings, err := openBackup(backupJSON)
	if err != nil {
		return "", err
	}
	key, label := name+"Off", strings.ToUpper(name)
	if name != "vk" && name != "dion" {
		return "", errors.New("неизвестный путь " + name)
	}
	delete(settings, key)
	if state == "off" {
		settings[key] = true
		if vk, dion, room, none := transports(settings, serverNamed(settings, server), roomDir); !vk && !dion {
			return "", errors.New("один из путей должен остаться включённым")
		} else if !vk && room == "" {
			return "", needsVK(none)
		}
		return edited(doc, label+": выключено")
	}
	return edited(doc, label+": включено")
}

func serverNamed(settings map[string]any, name string) map[string]any {
	list, _ := settings["servers"].([]any)
	for _, s := range list {
		if m, _ := s.(map[string]any); m != nil && m["serverName"] == name {
			return m
		}
	}
	return nil
}

// SetConns sets how many connections the server opens over "vk" or "dion".
// Returns {"backup","summary"} as JSON.
func SetConns(backupJSON, server, name, count string) (string, error) {
	doc, settings, err := openBackup(backupJSON)
	if err != nil {
		return "", err
	}
	srv := serverNamed(settings, server)
	if srv == nil {
		return "", fmt.Errorf("сервера %q нет", server)
	}
	key, most := "numConnections", 120
	if name == "dion" {
		key, most = "dionConnections", proxy.DIONMaxConns
	}
	n, err := strconv.Atoi(strings.TrimSpace(count))
	if err != nil || n < 1 || n > most {
		return "", fmt.Errorf("нужно число от 1 до %d", most)
	}
	srv[key] = n
	return edited(doc, fmt.Sprintf("%s: соединений %d", strings.ToUpper(name), n))
}

func roomLink(link string) (string, error) {
	room, err := proxy.DIONRoom(link)
	if err != nil {
		return "", err
	}
	return "https://dion.vc/event/" + room, nil
}
