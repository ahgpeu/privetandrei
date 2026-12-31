// SPDX-License-Identifier: MIT

package bridge

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testRoom = "https://dion.vc/event/room_1"

func backupOf(t *testing.T, raw string, err error) string {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	var out struct{ Backup string }
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	return out.Backup
}

func start(t *testing.T, backup string) (settings, error) {
	t.Helper()
	b, err := parseBackup(backup)
	if err != nil {
		t.Fatal(err)
	}
	return b.selectSettings("", "")
}

// said is a directory in which the server at 203.0.113.6:1 has named its room ("" = none).
func said(t *testing.T, room string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "dion-rooms.json"), []byte(`{"203.0.113.6:1":{"room":"`+room+`","given":""}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func startIn(t *testing.T, backup, dir string) (settings, error) {
	t.Helper()
	b, err := parseBackup(backup)
	if err != nil {
		t.Fatal(err)
	}
	return b.selectSettings("", dir)
}

func TestTransports(t *testing.T) {
	key := strings.Repeat("A", 43) + "="
	b := `{"version":1,"settings":{"vkLink":"https://calls.myteam.mail.ru/join/x","servers":[{"serverName":"S","peerAddress":"203.0.113.6:1","privateKey":"` + key + `","peerPublicKey":"` + key + `"}]}}`
	unknown, room, none := t.TempDir(), said(t, testRoom), said(t, "")

	// Both are on from the start. DION alone will do only once the room is known.
	for _, c := range []struct{ name, dir, shown, refusal string }{
		{"unknown", unknown, "true", "подключитесь один раз"}, {"none", none, "false", "не настроен под DION"}, {"room", room, "true", ""},
	} {
		if s, err := Transports(b, "S", c.dir); err != nil || s != `{"dion":true,"dionConns":8,"room":`+c.shown+`,"vk":true,"vkConns":30}` {
			t.Error(c.name, s, err)
		}
		if st, err := startIn(t, b, c.dir); err != nil || st.vkLink() == "" || !st.DIONOn || (st.dionRoom == testRoom) != (c.name == "room") {
			t.Errorf("%s: %+v %v", c.name, st, err)
		}
		_, err := SetTransport(b, "S", "vk", "off", c.dir)
		_, start := startIn(t, strings.Replace(b, `"settings":{`, `"settings":{"vkOff":true,`, 1), c.dir)
		for _, err := range []error{err, start} {
			if (err == nil) != (c.refusal == "") || err != nil && !strings.Contains(err.Error(), c.refusal) {
				t.Errorf("%s, VK off: %v", c.name, err)
			}
		}
	}
	if _, err := ApplyLink(b, testRoom); err == nil || !strings.Contains(err.Error(), "комнату DION") {
		t.Errorf("a room pasted as a server's link: %v", err)
	}

	raw, err := SetTransport(b, "S", "vk", "off", room)
	noVK := backupOf(t, raw, err)
	if st, err := startIn(t, noVK, room); err != nil || st.vkLink() != "" || st.dionRoom != testRoom {
		t.Fatalf("DION alone: %+v %v", st, err)
	}
	if _, err := SetTransport(noVK, "S", "dion", "off", room); err == nil {
		t.Error("both were switched off")
	}
	raw, err = SetTransport(noVK, "S", "vk", "on", room)
	raw, err = SetTransport(backupOf(t, raw, err), "S", "dion", "off", room)
	noDION := backupOf(t, raw, err)
	if st, err := startIn(t, noDION, room); err != nil || st.vkLink() == "" || st.DIONOn || st.dionRoom != "" {
		t.Fatalf("VK alone: %+v %v", st, err)
	}

	// A WRAP-A server knows VK's way alone.
	wrap := strings.Replace(noVK, `"serverName":"S"`, `"serverName":"S","useWrapA":true,"wrapAPassword":"p"`, 1)
	if _, err := startIn(t, wrap, room); err == nil || !strings.Contains(err.Error(), "VK") {
		t.Errorf("WRAP-A without VK: %v", err)
	}
	if s, err := Transports(wrap, "S", room); err != nil || !strings.Contains(s, `"room":false`) {
		t.Error("WRAP-A:", s, err)
	}
}

func TestServerLinkBringsTheRoom(t *testing.T) {
	key := strings.Repeat("A", 43) + "="
	given := func(address, room string) string {
		return link("connection", map[string]any{"serverName": "S", "peerAddress": address, "privateKey": key, "peerPublicKey": key, "useSrtp": true, "numConnections": 30, "dionLink": room}, true)
	}
	raw, err := ApplyLink("", given("203.0.113.6:1", ""))
	b := backupOf(t, raw, err)
	raw, err = SetConns(b, "S", "vk", "45")
	b = backupOf(t, raw, err)

	// The same link again, now with a room: the server is renewed, not doubled.
	raw, err = ApplyLink(b, given("203.0.113.6:1", testRoom))
	b = backupOf(t, raw, err)
	if _, sum := decodeEdit(t, raw); !strings.Contains(sum, "DION") || strings.Contains(sum, "room_1") {
		t.Error(sum)
	}
	calls := strings.Replace(b, `"settings":{`, `"settings":{"vkLink":"https://calls.myteam.mail.ru/join/x",`, 1)
	if st, err := start(t, calls); err != nil || st.dionRoom != testRoom || st.NumConns != 45 || strings.Count(b, "serverName") != 1 {
		t.Fatalf("%+v %v", st, err)
	}
	if st, err := startIn(t, calls, said(t, "https://dion.vc/event/older")); err != nil || st.dionRoom != testRoom {
		t.Errorf("the new link's room gave way to the one kept before it: %v", err)
	}
	raw, err = ApplyLink(b, given("203.0.113.5:1", ""))
	if b := backupOf(t, raw, err); strings.Count(b, "serverName") != 2 || strings.Count(b, testRoom) != 1 {
		t.Error("another server:", b)
	}

	// The editor does not show the room, and an edit does not lose it.
	fields, err := GetServer(b, "S")
	if err != nil || strings.Contains(fields, "dion") {
		t.Fatal(fields, err)
	}
	raw, err = SaveServer(b, "S", fields)
	if kept := backupOf(t, raw, err); strings.Count(kept, testRoom) != 1 {
		t.Error("an edit lost the room:", kept)
	}
}

// VK's service out of reach is no reason not to start while DION is there, and
// with VK off it is not asked at all.
func TestPrepareCallsWithDION(t *testing.T) {
	oldCreate, oldTry := createCall, tryCall
	defer func() { createCall, tryCall = oldCreate, oldTry }()
	asked := 0
	createCall = func() (string, error) { asked++; return "", errors.New("network error") }
	tryCall = func(string) error { asked++; return errors.New("network error") }

	server := `"servers":[{"serverName":"S","dionLink":"` + testRoom + `"}]`
	if _, err := PrepareCalls(`{"version":1,"settings":{`+server+`}}`, "another", ""); err == nil {
		t.Error("another server's room was counted")
	}
	raw, err := PrepareCalls(`{"version":1,"settings":{`+server+`}}`, "S", "")
	backupOf(t, raw, err)
	if asked == 0 {
		t.Error("VK was not tried")
	}
	asked = 0
	if _, err := PrepareCalls(`{"version":1,"settings":{"dionOff":true,`+server+`}}`, "S", ""); err == nil {
		t.Error("no way at all, and no error")
	}
	asked = 0
	raw, err = PrepareCalls(`{"version":1,"settings":{"vkOff":true,`+server+`}}`, "S", "")
	backupOf(t, raw, err)
	if asked != 0 {
		t.Error("VK is off and was asked")
	}
}

// Each way has its own number of connections, kept with the server and through
// an edit of it by hand.
func TestSetConns(t *testing.T) {
	key := strings.Repeat("A", 43) + "="
	b := `{"version":1,"settings":{"vkLink":"https://calls.myteam.mail.ru/join/x","servers":[{"serverName":"S","dionLink":"` + testRoom + `","peerAddress":"203.0.113.6:1","privateKey":"` + key + `","peerPublicKey":"` + key + `","useSrtp":true}]}}`
	raw, err := SetConns(b, "S", "vk", "45")
	b = backupOf(t, raw, err)
	raw, err = SetConns(b, "S", "dion", " 12 ")
	b = backupOf(t, raw, err)
	fields, err := GetServer(b, "S")
	if err != nil {
		t.Fatal(err)
	}
	raw, err = SaveServer(b, "S", fields)
	b = backupOf(t, raw, err)
	if st, err := start(t, b); err != nil || st.NumConns != 45 || st.DIONConns != 12 {
		t.Fatalf("%d + %d, %v", st.NumConns, st.DIONConns, err)
	}
	for _, c := range [][3]string{{"S", "vk", "121"}, {"S", "vk", "0"}, {"S", "dion", "33"}, {"S", "dion", ""}, {"no such", "vk", "5"}} {
		if _, err := SetConns(b, c[0], c[1], c[2]); err == nil {
			t.Errorf("%v was taken", c)
		}
	}
}
