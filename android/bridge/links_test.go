// SPDX-License-Identifier: MIT

package bridge

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

func decodeEdit(t *testing.T, out string) (map[string]any, string) {
	t.Helper()
	var r struct{ Backup, Summary string }
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(r.Backup), &doc); err != nil {
		t.Fatal(err)
	}
	return doc, r.Summary
}

func link(typ string, settings map[string]any, urlSafe bool) string {
	raw, _ := json.Marshal(map[string]any{"version": 1, "type": typ, "settings": settings})
	if urlSafe {
		return "privetandrei://import?data=" + base64.RawURLEncoding.EncodeToString(raw)
	}
	return "privetandrei://import?data=" + base64.StdEncoding.EncodeToString(raw)
}

func TestApplyLink(t *testing.T) {
	// connection: a new server, named uniquely, control characters gone; works with no backup at all
	conn := link("connection", map[string]any{"serverName": "main", "peerAddress": "5.6.7.8:9\n=x", "privateKey": key, "peerPublicKey": key, "useSrtp": true, "vkLink": "https://vk.com/call/join/AbCdEfGhIjKlMnOp", "vkAuth": true}, true)
	out, err := ApplyLink(backup(""), conn)
	if err != nil {
		t.Fatal(err)
	}
	doc, sum := decodeEdit(t, out)
	s := doc["settings"].(map[string]any)
	srv := s["servers"].([]any)[2].(map[string]any)
	if srv["serverName"] != "main 2" || srv["peerAddress"] != "5.6.7.8:9=x" || srv["vkLink"] != nil || s["vkAuth"] != nil || s["vkLink"] != " https://vk.com/call/join/x \n\n" || !strings.Contains(sum, `"main 2" (SRTP)`) {
		t.Fatalf("connection: %v / %s", srv, sum)
	}
	out, err = ApplyLink("", conn)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := parseBackup(func() string { var r struct{ Backup string }; _ = json.Unmarshal([]byte(out), &r); return r.Backup }())
	if list := b.servers(); len(list) != 1 || list[0].ServerName != "main" {
		t.Fatalf("fresh backup: %+v", list)
	}

	if old, err := ApplyLink("", strings.Replace(conn, "privetandrei:", "vkturnproxy:", 1)); err != nil || old != out { // links given out before the rename
		t.Fatalf("old scheme: %v", err)
	}

	for _, bad := range []string{
		link("calls", map[string]any{"vkLink": "https://vk.com/call/join/AbCdEfGhIjKlMnOp"}, true), // the app makes its own calls
		link("connection", map[string]any{"vkLink": "x"}, true),                                    // connection without a server
		link("full", map[string]any{}, true),                                                       // unknown type
		"wdtt://1.2.3.4:1:2:3:pw:hash",                                                             // another mode's scheme
		"privetandrei://import?data=%%%",                                                           // broken
		"privetandrei://other?data=" + strings.TrimPrefix(conn, "privetandrei://import?data="),
	} {
		if _, err := ApplyLink(backup(""), bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
