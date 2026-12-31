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
	if s, err := Transports(b, "S"); err != nil || s != `{"dion":true,"dionConns":8,"room":false,"vk":true,"vkConns":30}` {
		t.Fatal(s, err)
	}
	if st, err := start(t, b); err != nil || st.vkLink() == "" || st.DIONLink != "" {
		t.Fatalf("no room: %+v %v", st, err)
	}
	if _, err := SetTransport(b, "S", "vk", "off"); err == nil {
		t.Error("the only way was switched off")
	}

	// Each server has a room of its own, and no answer to the apps names it.
	raw, err := SetRoom(b, "S", " "+testRoom+"/ ")
	b = backupOf(t, raw, err)
	if s, err := Transports(b, "S"); err != nil || !strings.Contains(s, `"room":true`) || strings.Contains(s, "room_1") {
		t.Fatal(s, err)
	}
	if s, err := Transports(b, "another"); err != nil || !strings.Contains(s, `"room":false`) {
		t.Fatal(s, err)
	}
	if st, err := start(t, b); err != nil || st.vkLink() == "" || st.DIONLink != testRoom {
		t.Fatalf("both: %+v %v", st, err)
	}
	if _, err := SetRoom(b, "S", "https://dion.vc/about"); err == nil {
		t.Error("a DION page that is no room was taken")
	}
	if _, err := ApplyLink(b, testRoom); err == nil || !strings.Contains(err.Error(), "Своя комната DION") {
		t.Errorf("a room pasted as a server's link: %v", err)
	}

	raw, err = SetTransport(b, "S", "vk", "off")
	noVK := backupOf(t, raw, err)
	if st, err := start(t, noVK); err != nil || st.vkLink() != "" || st.DIONLink != testRoom {
		t.Fatalf("DION alone: %+v %v", st, err)
	}
	if _, err := SetTransport(noVK, "S", "dion", "off"); err == nil {
		t.Error("both were switched off")
	}
	raw, err = SetTransport(noVK, "S", "vk", "on")
	raw, err = SetTransport(backupOf(t, raw, err), "S", "dion", "off")
	noDION := backupOf(t, raw, err)
	if st, err := start(t, noDION); err != nil || st.vkLink() == "" || st.DIONLink != "" {
		t.Fatalf("VK alone: %+v %v", st, err)
	}

	// A WRAP-A server knows VK's way alone.
	wrap := strings.Replace(noVK, `"serverName":"S"`, `"serverName":"S","useWrapA":true,"wrapAPassword":"p"`, 1)
	if _, err := start(t, wrap); err == nil || !strings.Contains(err.Error(), "VK") {
		t.Errorf("WRAP-A without VK: %v", err)
	}
	if _, err := SetRoom(wrap, "S", testRoom); err == nil {
		t.Error("a WRAP-A server took a room")
	}
}

func TestServerLinkBringsTheRoom(t *testing.T) {
	key := strings.Repeat("A", 43) + "="
	given := func(address, room string) string {
		return link("connection", map[string]any{"serverName": "S", "peerAddress": address, "privateKey": key, "peerPublicKey": key, "useSrtp": true, "numConnections": 30, "dionLink": room}, true)
	}
	raw, err := ApplyLink("", given("203.0.113.5:1", ""))
	b := backupOf(t, raw, err)
	raw, err = SetConns(b, "S", "vk", "45")
	b = backupOf(t, raw, err)

	// The same link again, now with a room: the server is renewed, not doubled.
	raw, err = ApplyLink(b, given("203.0.113.5:1", testRoom))
	b = backupOf(t, raw, err)
	if _, sum := decodeEdit(t, raw); !strings.Contains(sum, "DION") || strings.Contains(sum, "room_1") {
		t.Error(sum)
	}
	if st, err := start(t, strings.Replace(b, `"settings":{`, `"settings":{"vkLink":"https://calls.myteam.mail.ru/join/x",`, 1)); err != nil || st.DIONLink != testRoom || st.NumConns != 45 || strings.Count(b, "serverName") != 1 {
		t.Fatalf("%+v %v", st, err)
	}
	raw, err = ApplyLink(b, given("203.0.113.6:1", ""))
	if b := backupOf(t, raw, err); strings.Count(b, "serverName") != 2 || strings.Count(b, testRoom) != 1 {
		t.Error("another server:", b)
	}

	// The editor says that there is a room and never which; an empty field keeps it.
	fields, err := GetServer(b, "S")
	if err != nil || !strings.Contains(fields, `"dionLink":"","dionSet":true`) {
		t.Fatal(fields, err)
	}
	raw, err = SaveServer(b, "S", fields)
	if kept := backupOf(t, raw, err); strings.Count(kept, testRoom) != 1 || strings.Contains(kept, "dionSet") {
		t.Error("an edit lost the room:", kept)
	}
	raw, err = SaveServer(b, "S", strings.Replace(fields, `"dionLink":""`, `"dionLink":"https://dion.vc/event/mine"`, 1))
	if own := backupOf(t, raw, err); !strings.Contains(own, "event/mine") || strings.Contains(own, testRoom) {
		t.Error("the user's own room:", own)
	}
	if _, err := SaveServer(b, "S", strings.Replace(fields, `"dionLink":""`, `"dionLink":"https://example.org/x"`, 1)); err == nil {
		t.Error("a link that is no room was saved")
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
	if _, err := PrepareCalls(`{"version":1,"settings":{`+server+`}}`, "another"); err == nil {
		t.Error("another server's room was counted")
	}
	raw, err := PrepareCalls(`{"version":1,"settings":{`+server+`}}`, "S")
	backupOf(t, raw, err)
	if asked == 0 {
		t.Error("VK was not tried")
	}
	asked = 0
	if _, err := PrepareCalls(`{"version":1,"settings":{"dionOff":true,`+server+`}}`, "S"); err == nil {
		t.Error("no way at all, and no error")
	}
	asked = 0
	raw, err = PrepareCalls(`{"version":1,"settings":{"vkOff":true,`+server+`}}`, "S")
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
