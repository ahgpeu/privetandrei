// SPDX-License-Identifier: MIT

package bridge

// The two ways to the server, both on by default and used at once: VK's calls,
// and a DION room (pkg/proxy/dion.go). In the backup's settings: "vkOff" and
// "dionOff"; in a server, the room's link, "dionLink", without which DION is not
// used there. The room is somebody's own, so the link never goes to the screen
// or the log: the apps learn only that there is one.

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
// as JSON: the two switches, whether the named server has a DION room, and how
// many connections it opens over each.
func Transports(backupJSON, server string) (string, error) {
	_, settings, err := openBackup(backupJSON)
	if err != nil {
		return "", err
	}
	srv := serverNamed(settings, server)
	vk, dion, room := transports(settings, srv)
	conns := func(key string, usual int) int {
		if n, ok := srv[key].(float64); ok {
			return int(n)
		}
		return usual
	}
	raw, _ := json.Marshal(map[string]any{"vk": vk, "dion": dion, "room": room, "vkConns": conns("numConnections", vkConns), "dionConns": conns("dionConnections", dionConns)})
	return string(raw), nil
}

func transports(settings, srv map[string]any) (vk, dion, room bool) {
	vkOff, _ := settings["vkOff"].(bool)
	dionOff, _ := settings["dionOff"].(bool)
	link, _ := srv["dionLink"].(string)
	wrapA, _ := srv["useWrapA"].(bool) // such a server knows VK's way alone
	_, err := proxy.DIONRoom(link)
	return !vkOff, !dionOff, err == nil && !wrapA
}

// SetTransport switches "vk" or "dion" ("on"/"off"); the last one that works
// with the named server stays. Returns {"backup","summary"} as JSON.
func SetTransport(backupJSON, server, name, state string) (string, error) {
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
		if vk, dion, room := transports(settings, serverNamed(settings, server)); !vk && !room {
			return "", errors.New("у этого сервера нет комнаты DION: без неё остаётся только путь через VK")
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

// SetRoom gives the server another DION room. Returns {"backup","summary"} as JSON.
func SetRoom(backupJSON, server, link string) (string, error) {
	doc, settings, err := openBackup(backupJSON)
	if err != nil {
		return "", err
	}
	srv := serverNamed(settings, server)
	if srv == nil {
		return "", fmt.Errorf("сервера %q нет", server)
	}
	if wrapA, _ := srv["useWrapA"].(bool); wrapA {
		return "", errors.New("этот сервер работает только через VK")
	}
	if srv["dionLink"], err = roomLink(link); err != nil {
		return "", err
	}
	return edited(doc, "Комната DION сохранена.")
}

func roomLink(link string) (string, error) {
	room, err := proxy.DIONRoom(link)
	if err != nil {
		return "", err
	}
	return "https://dion.vc/event/" + room, nil
}
