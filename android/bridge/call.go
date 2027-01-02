// SPDX-License-Identifier: MIT

package bridge

// The iOS app's way in. It has no gomobile: WireGuardBridge exports one C
// function (appCall) over Call, so the servers, the links and the calls are
// the same code on both phones.

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/cacggghp/vk-turn-proxy/pkg/outside"
)

// Call runs the named function on its string arguments (a JSON array) and
// returns {"result":…} or {"error":…} as JSON.
func Call(method, argsJSON string) string {
	out := map[string]string{}
	if result, err := dispatch(method, argsJSON); err != nil {
		out["error"] = err.Error()
	} else {
		out["result"] = result
	}
	raw, _ := json.Marshal(out)
	return string(raw)
}

func dispatch(method, argsJSON string) (string, error) {
	var a []string
	if err := json.Unmarshal([]byte(argsJSON), &a); err != nil {
		return "", fmt.Errorf("%s: arguments: %v", method, err)
	}
	fn, ok := map[string]struct {
		args int
		run  func() (string, error)
	}{
		"servers":      {1, func() (string, error) { return Servers(a[0]) }},
		"getServer":    {2, func() (string, error) { return GetServer(a[0], a[1]) }},
		"checkServer":  {1, func() (string, error) { return CheckServer(a[0]) }},
		"saveServer":   {3, func() (string, error) { return SaveServer(a[0], a[1], a[2]) }},
		"deleteServer": {2, func() (string, error) { return DeleteServer(a[0], a[1]) }},
		"applyLink":    {2, func() (string, error) { return ApplyLink(a[0], a[1]) }},
		"transports":   {3, func() (string, error) { return Transports(a[0], a[1], a[2]) }},
		"setConns":     {4, func() (string, error) { return SetConns(a[0], a[1], a[2], a[3]) }},
		"setTransport": {5, func() (string, error) { return SetTransport(a[0], a[1], a[2], a[3], a[4]) }},
		"publicKey":    {1, func() (string, error) { return PublicKey(a[0]) }},
		"prepareCalls": {3, func() (string, error) { return PrepareCalls(a[0], a[1], a[2]) }},
		"tunnelConfig": {5, func() (string, error) { return TunnelConfig(a[0], a[1], a[2], a[3], a[4]) }},
		"sites":        {1, func() (string, error) { return Sites(a[0]) }},
		"services":     {0, func() (string, error) { return Services(), nil }},
	}[method]
	if !ok {
		return "", fmt.Errorf("unknown method %q", method)
	}
	if len(a) != fn.args {
		return "", fmt.Errorf("%s: %d arguments, want %d", method, len(a), fn.args)
	}
	return fn.run()
}

// Sites checks the user's list of sites that go past the VPN and returns it as it is kept, one per line.
func Sites(text string) (string, error) {
	names, err := outside.Names(text)
	return strings.Join(names, "\n"), err
}

// Services are the ready exclusions, as JSON: [{"id","name","note"}]. In the list of sites "@" and the id stand for one.
func Services() string {
	raw, _ := json.Marshal(outside.Services)
	return string(raw)
}

// TunnelConfig is what the iOS tunnel extension starts the named server with:
// the providerConfiguration PacketTunnelProvider.startTunnel reads, as JSON.
// The same settings as Start; dataDir keeps this install's WRAP-A device id,
// roomDir is the one the extension keeps the servers' DION rooms in; sites is
// the list that goes past the VPN: what Sites returned, and "@" with the id for a service.
func TunnelConfig(backupJSON, serverName, dataDir, roomDir, sites string) (string, error) {
	b, err := parseBackup(backupJSON)
	if err != nil {
		return "", err
	}
	st, err := b.selectSettings(serverName, roomDir)
	if err != nil {
		return "", err
	}
	// The keys are WireGuardBridge's ProxyConfig; call_test.go holds the two together.
	core := map[string]any{
		"vk_link":                    st.vkLink(),
		"dion":                       st.DIONOn,
		"home_call":                  st.HomeCall,
		"dion_link":                  st.DIONLink,
		"dion_num_conns":             st.DIONConns,
		"peer_addr":                  st.PeerAddress,
		"turn_servers":               st.TurnServers,
		"use_dtls":                   true,
		"use_udp":                    st.UseUDP,
		"use_srtp":                   !st.UseWrapA,
		"num_conns":                  st.NumConns,
		"cred_pool_cooldown_seconds": int(st.CredPoolCooldown.Seconds()),
		"force_legacy_captcha":       st.ForceLegacyCaptcha,
		"uplink_pace_kib":            st.UplinkPaceKiB,
		"uplink_pace_burst_kib":      16,
	}
	dns := st.DNSServers
	if list := outside.New(strings.Fields(sites), nil); list != nil {
		core["sites"], core["sites_dns"] = strings.Fields(sites), dns
		dns = list.Servers(dns)
	}
	out := map[string]any{
		"server_name":    st.ServerName,
		"peer_address":   st.PeerAddress,
		"tunnel_address": st.TunnelAddress,
		"dns_servers":    strings.Join(dns, ","),
		"mtu":            fmt.Sprint(st.MTU), // the extension reads a string
		"mtu_explicit":   st.MTUExplicit,
		"use_wrap_a":     st.UseWrapA,
		"wg_config":      "", // WRAP-A: the server mints it
	}
	if st.UseWrapA {
		if st.DeviceID == "" {
			st.DeviceID = installID(dataDir)
		}
		core["use_wrap_a"], core["wrap_a_password"], core["device_id"] = true, st.WrapAPassword, st.DeviceID
	} else {
		out["wg_config"] = st.uapi(keepalive)
	}
	raw, err := json.Marshal(core)
	if err != nil {
		return "", err
	}
	out["proxy_config"] = string(raw)
	raw, err = json.Marshal(out)
	return string(raw), err
}
