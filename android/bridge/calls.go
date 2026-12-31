// SPDX-License-Identifier: MIT

package bridge

// The app keeps its own VK WorkSpace calls: created as a guest, no VK login,
// never shown to the user. The tunnel mints from the first link (every mint a
// fresh guest in that call); the others are spares that take its place when
// the service refuses it.

import (
	"errors"
	"fmt"
	"log"
	"net/url"
	"strings"

	"github.com/cacggghp/vk-turn-proxy/pkg/proxy"
)

const keptCalls = 3

// Swapped by tests: the network is not theirs to use.
var (
	createCall = proxy.CreateWorkspaceCall
	tryCall    = func(link string) error {
		_, err := proxy.GetVKCreds(link, nil, "", "", 0, 0, "", "")
		return err
	}
)

// isWorkspaceLink is a link CreateWorkspaceCall hands out:
// https://calls.myteam.mail.ru/join/<code>.
func isWorkspaceLink(s string) bool {
	u, err := url.Parse(strings.TrimSpace(s))
	return err == nil && u.Scheme == "https" && strings.EqualFold(u.Hostname(), "calls.myteam.mail.ru") &&
		strings.HasPrefix(u.Path, "/join/") && len(u.Path) > len("/join/")
}

// PrepareCalls makes the backup's call list fit to start: WorkSpace links only
// (old VK links and the VK login switch go), the first one answered by the
// service, keptCalls of them in all. Returns {"backup","summary"} as JSON; an
// error only when no usable call is left — and the server has no DION room to go through
// without one (transports.go; roomDir as there). With VK switched off nothing is asked of it.
func PrepareCalls(backupJSON, server, roomDir string) (string, error) {
	doc, settings, err := openBackup(backupJSON)
	if err != nil {
		return "", err
	}
	vk, dion, room, _ := transports(settings, serverNamed(settings, server), roomDir)
	if !vk {
		return edited(doc, "")
	}
	out, err := prepareCalls(doc, settings)
	if err != nil && dion && room != "" {
		log.Printf("app: going on through DION")
		return edited(doc, "")
	}
	return out, err
}

func prepareCalls(doc, settings map[string]any) (string, error) {
	var links []string
	for _, l := range splitLinks(fmt.Sprint(settings["vkLink"])) {
		if isWorkspaceLink(l) {
			links = append(links, l)
		}
	}
	dropped := 0
	for len(links) > 0 {
		err := tryCall(links[0])
		if err == nil {
			break
		}
		why := proxy.WorkspaceFailureForLog(err)
		if errors.Is(err, proxy.ErrWorkspaceCaptcha) || strings.Contains(why, "network error") {
			return "", unreachable(why) // not the call's fault: a new one would fail the same way
		}
		log.Printf("app: call link refused (%s) — dropped", why)
		links, dropped = links[1:], dropped+1
	}
	made := 0
	for len(links) < keptCalls {
		link, err := createCall() // says its own failure in the log
		if err != nil {
			if len(links) == 0 {
				return "", unreachable(proxy.WorkspaceFailureForLog(err))
			}
			break // spares are made next time
		}
		links, made = append(links, link), made+1
	}
	settings["vkLink"] = strings.Join(links, "\n")
	delete(settings, "vkAuth")
	summary := fmt.Sprintf("calls: %d kept, %d made, %d dropped", len(links)-made, made, dropped)
	if made > 0 || dropped > 0 {
		log.Printf("app: %s", summary)
	}
	return edited(doc, summary)
}

func unreachable(why string) error {
	log.Printf("app: no call to connect through — %s", why)
	return errors.New("не удалось подготовить подключение: сервис звонков не отвечает. Проверьте интернет и попробуйте ещё раз")
}
