// SPDX-License-Identifier: MIT

package bridge

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestKeys(t *testing.T) {
	// RFC 7748 §6.1: Alice's private key and its public key.
	pub, err := PublicKey("dwdtCnMYpX08FsFyUbJmRd9ML4frwJkqsXf7pR25LCo=")
	if err != nil || pub != "hSDwCYkwp1R0i33ctD73Wg2/Og0mOBr066SpjqqbTmo=" {
		t.Fatalf("PublicKey = %q, %v", pub, err)
	}
	k, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := PublicKey(k); err != nil || k == key {
		t.Fatalf("GenerateKey %q: %v", k, err)
	}
	if _, err := PublicKey("short"); err == nil {
		t.Fatal("bad key accepted")
	}
}

func fields(name, peer string) string {
	raw, _ := json.Marshal(editorFields{ServerName: name, PeerAddress: peer, PrivateKey: key, PeerPublicKey: key,
		TunnelAddress: "10.66.66.3/24", DNSServers: "1.1.1.1, 8.8.8.8", NumConnections: 40})
	return string(raw)
}

func TestSaveServer(t *testing.T) {
	// an edit keeps the keys the editor does not show
	in := strings.Replace(backup(""), `"serverName":"main",`, `"serverName":"main","futureKey":1,`, 1)
	out, err := SaveServer(in, "main", fields("main", "9.9.9.9:443"))
	if err != nil {
		t.Fatal(err)
	}
	doc, sum := decodeEdit(t, out)
	srv := doc["settings"].(map[string]any)["servers"].([]any)[1].(map[string]any)
	if srv["peerAddress"] != "9.9.9.9:443" || srv["numConnections"] != 40.0 || srv["futureKey"] != 1.0 || !strings.Contains(sum, "Сохранён") {
		t.Fatalf("edit: %v / %s", srv, sum)
	}
	// rename onto another server's name is refused
	if _, err := SaveServer(in, "main", fields("wrap", "9.9.9.9:443")); err == nil {
		t.Fatal("duplicate name accepted")
	}
	// a new server with no backup at all is SRTP and readable back
	out, err = SaveServer("", "", fields("home", "h.example:56000"))
	if err != nil {
		t.Fatal(err)
	}
	var r struct{ Backup string }
	_ = json.Unmarshal([]byte(out), &r)
	got, _ := GetServer(r.Backup, "home")
	var f editorFields
	_ = json.Unmarshal([]byte(got), &f)
	if f.PeerAddress != "h.example:56000" || f.NumConnections != 40 {
		t.Fatalf("round trip: %+v", f)
	}
	b, _ := parseBackup(r.Backup)
	if b.servers()[0].mode() != "SRTP" {
		t.Fatal("new server is not SRTP")
	}
	for _, bad := range []string{fields("", "a:1"), fields("x", "no-port"), fields("x", "a:1\n=b"),
		strings.Replace(fields("x", "a:1"), key, "AAAA", 1), strings.Replace(fields("x", "a:1"), "10.66.66.3/24", "10.66.66.3", 1)} {
		if _, err := SaveServer("", "", bad); err == nil {
			t.Errorf("accepted %s", bad)
		} else if strings.Contains(err.Error(), key) {
			t.Errorf("error carries the key: %v", err)
		}
	}
	// WRAP-A: address and password are enough; switching an SRTP server to it drops the keys
	wa, _ := json.Marshal(editorFields{ServerName: "main", PeerAddress: "5.5.5.5:56000", NumConnections: 30, UseWrapA: true, WrapAPassword: "secret"})
	out, err = SaveServer(backup(""), "main", string(wa))
	if err != nil {
		t.Fatal(err)
	}
	doc, _ = decodeEdit(t, out)
	srv = doc["settings"].(map[string]any)["servers"].([]any)[1].(map[string]any)
	if srv["useWrapA"] != true || srv["useSrtp"] != false || srv["privateKey"] != nil || srv["wrapAPassword"] != "secret" {
		t.Fatalf("WRAP-A save: %v", srv)
	}
	_ = json.Unmarshal([]byte(out), &r)
	if b, _ := parseBackup(r.Backup); b.servers()[1].mode() != "SRTP-WRAP-A" {
		t.Fatal("not WRAP-A after save")
	}
	nopw, _ := json.Marshal(editorFields{ServerName: "x", PeerAddress: "5.5.5.5:1", NumConnections: 30, UseWrapA: true})
	if _, err := SaveServer("", "", string(nopw)); err == nil {
		t.Fatal("WRAP-A without a password accepted")
	}

	// defaults for a new server
	def, _ := GetServer("", "")
	if !strings.Contains(def, `"numConnections":30`) || !strings.Contains(def, "192.168.102.3/24") {
		t.Fatalf("defaults: %s", def)
	}
}

// The friend's path from an empty app: a WRAP-A server by hand, then the calls the app makes — and it starts.
func TestFreshInstallPath(t *testing.T) {
	wa, _ := json.Marshal(editorFields{ServerName: "Друг", PeerAddress: "5.5.5.5:56000", NumConnections: 30, UseWrapA: true, WrapAPassword: "pw"})
	out, err := SaveServer("", "", string(wa))
	if err != nil {
		t.Fatal(err)
	}
	var r struct{ Backup string }
	_ = json.Unmarshal([]byte(out), &r)
	if _, err := Start(r.Backup, "", t.TempDir(), ""); err == nil || !strings.Contains(err.Error(), "call link") {
		t.Fatalf("started without a call: %v", err)
	}
	fakeCalls(t, nil)
	if out, err = PrepareCalls(r.Backup, "", ""); err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal([]byte(out), &r)
	b, _ := parseBackup(r.Backup)
	st, err := b.selectSettings("", "")
	if err != nil || !st.UseWrapA || st.ServerName != "Друг" || len(st.VKLinks) != keptCalls {
		t.Fatalf("ready to start: %+v %v", st, err)
	}
}

func TestCheckAndDelete(t *testing.T) {
	bad, _ := json.Marshal(editorFields{PeerAddress: "1.2.3.4:99999", NumConnections: 0, UseWrapA: true})
	got, err := CheckServer(string(bad))
	if err != nil || !strings.Contains(got, `"serverName"`) || !strings.Contains(got, `"peerAddress"`) || !strings.Contains(got, `"wrapAPassword"`) || !strings.Contains(got, `"numConnections"`) || strings.Contains(got, "privateKey") {
		t.Fatalf("CheckServer: %s %v", got, err)
	}
	if ok, _ := CheckServer(fields("x", "a:1")); ok != "{}" {
		t.Fatalf("good fields flagged: %s", ok)
	}
	out, err := DeleteServer(backup(""), "main")
	if err != nil {
		t.Fatal(err)
	}
	var r struct{ Backup, Summary string }
	_ = json.Unmarshal([]byte(out), &r)
	b, _ := parseBackup(r.Backup)
	for _, s := range b.servers() {
		if s.ServerName == "main" {
			t.Fatal("main still there")
		}
	}
	if len(b.servers()) == 0 || !strings.Contains(r.Summary, "удалён") {
		t.Fatalf("delete took too much: %s", r.Summary)
	}
	if _, err := DeleteServer(backup(""), "nope"); err == nil {
		t.Fatal("deleting a missing server succeeded")
	}
}
