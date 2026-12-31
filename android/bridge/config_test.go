// SPDX-License-Identifier: MIT

package bridge

import (
	"encoding/json"
	"strings"
	"testing"
)

const key = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=" // 32 bytes 00..1f

func backup(extra string) string {
	return `{"version":1,"settings":{"vkLink":" https://vk.com/call/join/x \n\n","tunnelMTU":0` + extra + `,
	 "servers":[
	  {"serverName":"wrap","useWrapA":true,"privateKey":"` + key + `","peerPublicKey":"` + key + `","peerAddress":"1.2.3.4:56000"},
	  {"serverName":"main","privateKey":"` + key + `","peerPublicKey":"` + key + `","peerAddress":"1.2.3.4:56000","dnsServers":"8.8.8.8, example.org 9.9.9.9","turnServerOverride":""}]}}`
}

func TestSelectSettings(t *testing.T) {
	b, err := parseBackup(backup(""))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.selectSettings("", ""); err == nil || !strings.Contains(err.Error(), `"wrap"`) { // the first carried server: WRAP-A, no password
		t.Fatalf("default pick: %v", err)
	}
	st, err := b.selectSettings("main", "")
	if err != nil {
		t.Fatal(err)
	}
	if st.ServerName != "main" || st.TunnelAddress != "192.168.102.3/24" || st.NumConns != 30 || st.MTU != 1280 ||
		strings.Join(st.DNSServers, ",") != "8.8.8.8,9.9.9.9" || len(st.VKLinks) != 1 || st.UseUDP {
		t.Fatalf("defaults: %+v", st)
	}
	if _, err := b.selectSettings("wrap", ""); err == nil || !strings.Contains(err.Error(), "пароль") {
		t.Fatalf("WRAP-A server without a password: %v", err)
	}
	bw, _ := parseBackup(strings.Replace(backup(""), `"useWrapA":true,`, `"useWrapA":true,"wrapAPassword":"pw",`, 1))
	if st, err := bw.selectSettings("wrap", ""); err != nil || !st.UseWrapA || st.WrapAPassword != "pw" {
		t.Fatalf("WRAP-A server: %+v %v", st, err)
	}
	csq, _ := parseBackup(strings.Replace(backup(""), `"useWrapA":true`, `"useCsqtt":true`, 1))
	if _, err := csq.selectSettings("wrap", ""); err == nil || !strings.Contains(err.Error(), "csqtt") {
		t.Fatalf("csqtt server: %v", err)
	}
	if _, err := b.selectSettings("nope", ""); err == nil {
		t.Fatal("missing server accepted")
	}
	u := st.uapi(25)
	if !strings.Contains(u, "private_key=000102030405") || !strings.Contains(u, "endpoint=1.2.3.4:56000") || strings.Contains(u, "preshared_key") {
		t.Fatalf("uapi: %s", u)
	}
	if poolSize(30) != 6 || poolSize(31) != 8 {
		t.Fatal("poolSize")
	}
}

func TestRefusals(t *testing.T) {
	bad := strings.Replace(backup(""), `"1.2.3.4:56000","dnsServers"`, `"1.2.3.4:56000\nx=y","dnsServers"`, 1)
	b, _ := parseBackup(bad)
	if _, err := b.selectSettings("main", ""); err == nil || strings.Contains(err.Error(), key) {
		t.Fatalf("control character in peerAddress: %v", err)
	}
	if _, err := parseBackup(`{"version":2}`); err == nil {
		t.Fatal("version 2 accepted")
	}
}

func TestLegacyAndServers(t *testing.T) {
	raw := `{"version":1,"settings":{"vkLink":"l","privateKey":"` + key + `","peerPublicKey":"` + key + `","peerAddress":"h:1"}}`
	out, err := Servers(raw)
	if err != nil {
		t.Fatal(err)
	}
	var list []map[string]string
	_ = json.Unmarshal([]byte(out), &list)
	if len(list) != 1 || list[0]["name"] != "Server1" || list[0]["mode"] != "SRTP" {
		t.Fatalf("servers: %s", out)
	}
}
