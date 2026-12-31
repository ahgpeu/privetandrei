// SPDX-License-Identifier: MIT

package bridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/cacggghp/vk-turn-proxy/pkg/proxy"
)

// fakeCalls puts a call service in place: the links in refuse are dead, every
// new call is ws(100+n).
func fakeCalls(t *testing.T, refuse map[string]error) *int {
	t.Helper()
	c, tr := createCall, tryCall
	t.Cleanup(func() { createCall, tryCall = c, tr })
	n := 0
	createCall = func() (string, error) { n++; return ws(100 + n), nil }
	tryCall = func(l string) error { return refuse[l] }
	return &n
}

func ws(i int) string { return fmt.Sprintf("https://calls.myteam.mail.ru/join/code%d", i) }

func links(t *testing.T, out string) []string {
	t.Helper()
	doc, _ := decodeEdit(t, out)
	s := doc["settings"].(map[string]any)
	if _, ok := s["vkAuth"]; ok {
		t.Fatal("the VK login switch stayed")
	}
	return splitLinks(s["vkLink"].(string))
}

func withLinks(l ...string) string {
	raw, _ := json.Marshal(map[string]any{"version": 1, "settings": map[string]any{"vkLink": strings.Join(l, "\n"), "vkAuth": true, "servers": []any{}}})
	return string(raw)
}

func TestPrepareCalls(t *testing.T) {
	dead := errors.New("workspace step5 (vchat.joinConversationByLink): okcdn error 1")

	n := fakeCalls(t, nil)
	out, err := PrepareCalls(withLinks("https://vk.com/call/join/AbCdEfGhIjKlMnOp"), "", "") // an upgrade: the VK link goes
	if err != nil || len(links(t, out)) != keptCalls || *n != keptCalls {
		t.Fatalf("fresh: %v %s", err, out)
	}

	out, err = PrepareCalls(withLinks(ws(1), ws(2), ws(3)), "", "") // nothing to do
	if err != nil || strings.Join(links(t, out), " ") != ws(1)+" "+ws(2)+" "+ws(3) || *n != keptCalls {
		t.Fatalf("kept: %v %s", err, out)
	}

	fakeCalls(t, map[string]error{ws(1): dead, ws(2): dead}) // the spare takes over, two are made
	out, err = PrepareCalls(withLinks(ws(1), ws(2), ws(3)), "", "")
	if err != nil || strings.Join(links(t, out), " ") != ws(3)+" "+ws(101)+" "+ws(102) {
		t.Fatalf("dead: %v %s", err, out)
	}

	fakeCalls(t, map[string]error{ws(1): fmt.Errorf("step1: %w", proxy.ErrWorkspaceCaptcha)}) // not the call's fault
	if _, err = PrepareCalls(withLinks(ws(1)), "", ""); err == nil {
		t.Fatal("a captcha dropped the call")
	}

	fakeCalls(t, map[string]error{ws(1): dead})
	createCall = func() (string, error) { return "", dead }
	if _, err = PrepareCalls(withLinks(ws(1)), "", ""); err == nil {
		t.Fatal("no call at all and no error")
	}
	if out, err = PrepareCalls(withLinks(ws(2)), "", ""); err != nil || len(links(t, out)) != 1 { // one good call is enough to start
		t.Fatalf("one left: %v %s", err, out)
	}
}
