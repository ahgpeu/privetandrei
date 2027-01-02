// SPDX-License-Identifier: MIT

package bridge

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/cacggghp/vk-turn-proxy/pkg/outside"
)

func call(t *testing.T, method string, args ...string) (result, failure string) {
	t.Helper()
	raw, _ := json.Marshal(args)
	var out struct{ Result, Error string }
	if err := json.Unmarshal([]byte(Call(method, string(raw))), &out); err != nil {
		t.Fatal(err)
	}
	return out.Result, out.Error
}

// What the iOS app asks for, and the failures it would show.
func TestCall(t *testing.T) {
	fields := `{"serverName":"A","peerAddress":"203.0.113.5:56000","wrapAPassword":"pass","useWrapA":true,"numConnections":30,"dnsServers":""}`
	res, fail := call(t, "saveServer", "", "", fields)
	if fail != "" {
		t.Fatal(fail)
	}
	var saved struct{ Backup string }
	_ = json.Unmarshal([]byte(res), &saved)
	if list, _ := call(t, "servers", saved.Backup); !strings.Contains(list, `"SRTP-WRAP-A"`) {
		t.Fatalf("servers: %s", list)
	}
	for _, c := range [][]string{{"nope"}, {"servers"}, {"servers", "{"}, {"tunnelConfig", saved.Backup, "A", t.TempDir(), "", ""}} {
		if _, fail := call(t, c[0], c[1:]...); fail == "" {
			t.Errorf("%v: no error", c[0]) // the last one: no call prepared yet
		}
	}
	if out := Call("servers", "not json"); !strings.Contains(out, `"error"`) {
		t.Error(out)
	}
}

// TunnelConfig carries every key the extension and its Go side read, under
// the names THEY use: a typo here is a tunnel that silently starts wrong.
func TestTunnelConfig(t *testing.T) {
	key := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	backup := `{"version":1,"settings":{"vkLink":"https://calls.myteam.mail.ru/join/x","servers":[
		{"serverName":"W","peerAddress":"203.0.113.5:56000","useWrapA":true,"wrapAPassword":"pa\"ss"},
		{"serverName":"S","peerAddress":"203.0.113.6:56001","privateKey":"` + key + `","peerPublicKey":"` + key + `","tunnelAddress":"10.0.0.2/24","dnsServers":"1.1.1.1, 8.8.8.8","numConnections":20}]}}`
	dir, sites := t.TempDir(), ""
	read := func(name string) (out, core map[string]any) {
		raw, fail := call(t, "tunnelConfig", backup, name, dir, "", sites)
		if fail != "" {
			t.Fatal(fail)
		}
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(out["proxy_config"].(string)), &core); err != nil {
			t.Fatal(err)
		}
		return out, core
	}

	out, core := read("W")
	if out["use_wrap_a"] != true || out["wg_config"] != "" || core["wrap_a_password"] != `pa"ss` || core["use_srtp"] != false {
		t.Errorf("WRAP-A: %v", out)
	}
	if _, again := read("W"); core["device_id"] == "" || core["device_id"] != again["device_id"] {
		t.Error("WRAP-A: the device id must stay the same: the server binds the password to it")
	}
	bridgeSrc := source(t, "../../WireGuardBridge/bridge.go")
	for k := range core {
		if !strings.Contains(bridgeSrc, `json:"`+k) {
			t.Errorf("ProxyConfig has no %q", k)
		}
	}

	out, core = read("S")
	if out["dns_servers"] != "1.1.1.1,8.8.8.8" || out["mtu"] != "1280" || out["tunnel_address"] != "10.0.0.2/24" ||
		!strings.HasPrefix(out["wg_config"].(string), "private_key=") || core["use_srtp"] != true || core["num_conns"] != 20.0 {
		t.Errorf("SRTP: %v", out)
	}
	if _, ok := core["use_wrap_a"]; ok {
		t.Error("SRTP: WRAP-A keys leaked in")
	}
	if _, ok := core["sites"]; ok {
		t.Error("an empty list of sites reached the tunnel")
	}
	sites, _ = call(t, "sites", "https://www.gosuslugi.ru/, sberbank.ru")
	if out, core := read("S"); out["dns_servers"] != "198.18.0.53" || fmt.Sprint(core["sites"], core["sites_dns"]) != "[gosuslugi.ru sberbank.ru] [1.1.1.1 8.8.8.8]" {
		t.Errorf("sites: dns %v, %v %v", out["dns_servers"], core["sites"], core["sites_dns"])
	} else {
		for _, k := range []string{"sites", "sites_dns"} {
			if !strings.Contains(bridgeSrc, `json:"`+k+`,`) {
				t.Errorf("ProxyConfig has no %q", k)
			}
		}
	}
	sites = outside.Whitelist + "\n" // what the apps send with the switch on and no sites
	if out, core := read("S"); out["dns_servers"] != "198.18.0.53" || fmt.Sprint(core["sites"]) != "[@whitelist]" {
		t.Errorf("the switch: dns %v, %v", out["dns_servers"], core["sites"])
	}
	for _, app := range []string{"../app/src/main/java/app/privetandrei/Store.kt", "../../ios/App/Store.swift"} {
		if !strings.Contains(source(t, app), `"`+outside.Whitelist+`\n`) {
			t.Errorf("%s does not say %s", app, outside.Whitelist)
		}
	}
	provider := source(t, "../../VKTurnProxy/PacketTunnel/PacketTunnelProvider.swift")
	for k := range out {
		if k != "server_name" && k != "peer_address" && !strings.Contains(provider, `config["`+k+`"]`) {
			t.Errorf("the extension does not read %q", k)
		}
	}
}

func source(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
