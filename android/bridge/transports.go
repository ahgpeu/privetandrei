// SPDX-License-Identifier: MIT

package bridge

// The two ways to the server, both on by default and used at once: VK's calls,
// and a DION room (pkg/proxy/dion.go). In the backup's settings: "vkOff",
// "dionOff" and the room's link, "dionLink"; without a room DION is not used.

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/cacggghp/vk-turn-proxy/pkg/proxy"
)

// Transports returns {"vk":bool,"dion":bool,"room":"…"} as JSON: the two
// switches, and the DION room's name ("" = none given yet).
func Transports(backupJSON string) (string, error) {
	_, settings, err := openBackup(backupJSON)
	if err != nil {
		return "", err
	}
	vk, dion, room := transports(settings)
	raw, _ := json.Marshal(map[string]any{"vk": vk, "dion": dion, "room": room})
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

// setRoom keeps a DION room's link; false when link is not one.
func setRoom(settings map[string]any, link string) (room string, ok bool) {
	room, err := proxy.DIONRoom(link)
	if err != nil {
		return "", false
	}
	settings["dionLink"] = "https://dion.vc/event/" + room
	return room, true
}
