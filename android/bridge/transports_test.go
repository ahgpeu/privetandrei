// SPDX-License-Identifier: MIT

package bridge

import (
	"encoding/json"
	"errors"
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
	return b.selectSettings("")
}

func TestTransports(t *testing.T) {
	key := strings.Repeat("A", 43) + "="
	b := `{"version":1,"settings":{"vkLink":"https://calls.myteam.mail.ru/join/x","servers":[{"serverName":"S","peerAddress":"203.0.113.6:1","privateKey":"` + key + `","peerPublicKey":"` + key + `"}]}}`

	// Both are on from the start; without a room there is one way only, and it stays.
	if s, err := Transports(b, "S"); err != nil || s != `{"dion":true,"dionConns":8,"room":"","vk":true,"vkConns":30}` {
		t.Fatal(s, err)
	}
	if st, err := start(t, b); err != nil || st.vkLink() == "" || st.DIONLink != "" {
		t.Fatalf("no room: %+v %v", st, err)
	}
	if _, err := SetTransport(b, "vk", "off"); err == nil {
		t.Error("the only way was switched off")
	}

	// The room comes as DION's own link.
	raw, err := ApplyLink(b, " "+testRoom+"/ ")
	b = backupOf(t, raw, err)
	if st, err := start(t, b); err != nil || st.vkLink() == "" || st.DIONLink != testRoom {
		t.Fatalf("both: %+v %v", st, err)
	}
	if _, err := ApplyLink(b, "https://dion.vc/about"); err == nil {
		t.Error("a DION page that is no room was taken")
	}

	raw, err = SetTransport(b, "vk", "off")
	noVK := backupOf(t, raw, err)
	if st, err := start(t, noVK); err != nil || st.vkLink() != "" || st.DIONLink != testRoom {
		t.Fatalf("DION alone: %+v %v", st, err)
	}
	if _, err := SetTransport(noVK, "dion", "off"); err == nil {
		t.Error("both were switched off")
	}
	raw, err = SetTransport(noVK, "vk", "on")
	raw, err = SetTransport(backupOf(t, raw, err), "dion", "off")
	noDION := backupOf(t, raw, err)
	if st, err := start(t, noDION); err != nil || st.vkLink() == "" || st.DIONLink != "" {
		t.Fatalf("VK alone: %+v %v", st, err)
	}

	// A WRAP-A server knows VK's way alone.
	wrap := strings.Replace(noVK, `"serverName":"S"`, `"serverName":"S","useWrapA":true,"wrapAPassword":"p"`, 1)
	if _, err := start(t, wrap); err == nil || !strings.Contains(err.Error(), "VK") {
		t.Errorf("WRAP-A without VK: %v", err)
	}
}

func TestServerLinkBringsTheRoom(t *testing.T) {
	raw, err := addServer(map[string]any{}, map[string]any{}, map[string]any{"peerAddress": "203.0.113.5:1", "dionLink": testRoom})
	if err != nil || strings.Contains(raw, "dionLink") { // edited marshals doc, which here has no settings
		t.Fatal(raw, err)
	}
	doc, settings, _ := openBackup("")
	raw, err = addServer(doc, settings, map[string]any{"peerAddress": "203.0.113.5:1", "dionLink": testRoom})
	if b := backupOf(t, raw, err); strings.Count(b, "dionLink") != 1 {
		t.Error("the room is the app's setting, not the server's:", b)
	}
	if _, _, room := transports(settings); room != "room_1" {
		t.Errorf("room %q", room)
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

	raw, err := PrepareCalls(`{"version":1,"settings":{"dionLink":"` + testRoom + `"}}`)
	backupOf(t, raw, err)
	if asked == 0 {
		t.Error("VK was not tried")
	}
	asked = 0
	if _, err := PrepareCalls(`{"version":1,"settings":{"dionOff":true,"dionLink":"` + testRoom + `"}}`); err == nil {
		t.Error("no way at all, and no error")
	}
	asked = 0
	raw, err = PrepareCalls(`{"version":1,"settings":{"vkOff":true,"dionLink":"` + testRoom + `"}}`)
	backupOf(t, raw, err)
	if asked != 0 {
		t.Error("VK is off and was asked")
	}
}

// Each way has its own number of connections, kept with the server and through
// an edit of it by hand.
func TestSetConns(t *testing.T) {
	key := strings.Repeat("A", 43) + "="
	b := `{"version":1,"settings":{"vkLink":"https://calls.myteam.mail.ru/join/x","dionLink":"` + testRoom + `","servers":[{"serverName":"S","peerAddress":"203.0.113.6:1","privateKey":"` + key + `","peerPublicKey":"` + key + `","useSrtp":true}]}}`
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
