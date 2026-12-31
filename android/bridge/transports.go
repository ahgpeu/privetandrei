// SPDX-License-Identifier: MIT

package bridge

// The two ways to the server, both on by default and used at once: VK's calls,
// and a DION room (pkg/proxy/dion.go). In the backup's settings: "vkOff",
// "dionOff" and the room's link, "dionLink"; without a room DION is not used.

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

// Transports returns {"vk":bool,"dion":bool,"room":"…","vkConns":n,"dionConns":n}
// as JSON: the two switches, the DION room's name ("" = none given yet), and how
// many connections the named server opens over each.
func Transports(backupJSON, server string) (string, error) {
	_, settings, err := openBackup(backupJSON)
	if err != nil {
		return "", err
	}
	vk, dion, room := transports(settings)
	srv := serverNamed(settings, server)
	conns := func(key string, usual int) int {
		if n, ok := srv[key].(float64); ok {
			return int(n)
		}
		return usual
	}
	raw, _ := json.Marshal(map[string]any{"vk": vk, "dion": dion, "room": room, "vkConns": conns("numConnections", vkConns), "dionConns": conns("dionConnections", dionConns)})
	return string(raw), nil
}

func transports(settings map[string]any) (vk, dion bool, room string) {
	vkOff, _ := settings["vkOff"].(bool)
	dionOff, _ := settings["dionOff"].(bool)
	link, _ := settings["dionLink"].(string)
	room, _ = proxy.DIONRoom(link)
	return !vkOff, !dionOff, room
}

// SetTransport switches "vk" or "dion" ("on"/"off"); the last working one
// stays. Returns {"backup","summary"} as JSON.
func SetTransport(backupJSON, name, state string) (string, error) {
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
		if vk, dion, room := transports(settings); !vk && room == "" {
			return "", errors.New("сначала добавьте комнату DION: без неё останется только путь через VK")
		} else if !vk && !dion {
			return "", errors.New("один из путей должен остаться включённым")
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

// setRoom keeps a DION room's link; false when link is not one.
func setRoom(settings map[string]any, link string) (room string, ok bool) {
	room, err := proxy.DIONRoom(link)
	if err != nil {
		return "", false
	}
	settings["dionLink"] = "https://dion.vc/event/" + room
	return room, true
}
