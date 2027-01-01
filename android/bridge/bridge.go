// SPDX-License-Identifier: MIT

// Package bridge is the Android app's way into the Go core (gomobile bind; the
// iOS app shares its servers, links and calls through Call, see call.go):
// the console client's start (tools/vk-turn-proxy-console, main.go) with the
// TUN handed over by VpnService instead of one the process creates.
// One tunnel per process; every export is safe to call from any thread.
package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun"

	"github.com/cacggghp/vk-turn-proxy/pkg/outside"
	"github.com/cacggghp/vk-turn-proxy/pkg/proxy"
	"github.com/cacggghp/vk-turn-proxy/pkg/turnbind"
)

const keepalive = 25 // the app's persistent keepalive, seconds

var (
	mu       sync.Mutex
	cur      *tunnel
	netUp    = true        // the last NetworkChanged reading
	downStop chan struct{} // closes the hold of a network-less stretch (holdWhileDown)
)

type tunnel struct {
	st   settings
	p    *proxy.Proxy
	dev  *device.Device
	prov *proxy.WrapAProvision // WRAP-A: what the server minted (Provision)

	sites *outside.Sites // what goes past the VPN by its name; nil = nothing
}

// SetLogFile appends the core's log to path (the app shows its tail).
func SetLogFile(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	log.SetOutput(f)
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
	return nil
}

// Servers lists the backup's servers as JSON: [{"name":…,"mode":…}].
func Servers(backupJSON string) (string, error) {
	b, err := parseBackup(backupJSON)
	if err != nil {
		return "", err
	}
	type entry struct {
		Name string `json:"name"`
		Mode string `json:"mode"`
	}
	out := []entry{}
	for _, s := range b.servers() {
		out = append(out, entry{s.ServerName, s.mode()})
	}
	raw, _ := json.Marshal(out)
	return string(raw), nil
}

// Start starts the proxy for the named server (the first one this build
// carries when name is "") with its files in dataDir, and returns
// {"server","mode"} as JSON; the network settings come from Provision.
// The backup's call list is what PrepareCalls made; the first link is used.
// sites is the list Sites returned.
func Start(backupJSON, serverName, dataDir, sites string) (string, error) {
	b, err := parseBackup(backupJSON)
	if err != nil {
		return "", err
	}
	st, err := b.selectSettings(serverName, dataDir)
	if err != nil {
		return "", err
	}
	mu.Lock()
	defer mu.Unlock()
	if cur != nil {
		return "", errors.New("туннель уже запущен")
	}
	proxy.SetForceLegacyCaptcha(st.ForceLegacyCaptcha)
	proxy.SetUplinkPace(st.UplinkPaceKiB, 16) // 0 turns it off; 16 KiB: the app's burst
	proxy.SetVKCookieAuth(false, "", nil)     // no VK login: guests of the app's own call
	if st.UseWrapA && st.DeviceID == "" {
		st.DeviceID = installID(dataDir) // GETCONF binds the server's config to it: stable across starts
	}
	roomDir := ""
	if st.DIONOn {
		roomDir = dataDir
	}
	p := proxy.NewProxy(proxy.Config{
		PeerAddr:         st.PeerAddress,
		TurnServers:      st.TurnServers,
		VKLink:           st.vkLink(),
		HomeCall:         st.HomeCall,
		DIONLink:         st.DIONLink,
		DIONRoomDir:      roomDir,
		DIONConns:        st.DIONConns,
		DIONCachePath:    filepath.Join(dataDir, "dion-pass.json"), // good for 12 hours, also where DION's site does not open
		UseDTLS:          true,
		UseSrtp:          !st.UseWrapA,
		UseWrapA:         st.UseWrapA,
		WrapAPassword:    st.WrapAPassword,
		DeviceID:         st.DeviceID,
		UseUDP:           st.UseUDP,
		NumConns:         st.NumConns,
		CredPoolCooldown: st.CredPoolCooldown,
		CredCachePath:    "", // a fresh guest costs 0.15 s; a cache would bring back the cooldowns of the last network change
		CaptchaSolver:    func(string) (string, error) { return "", errors.New("no captcha UI") },
		GOMAXPROCS:       -1,
		CredPoolSize:     poolSize(st.NumConns),
	})
	cur = &tunnel{st: st, p: p, sites: outside.New(strings.Fields(sites), func(ctx context.Context, name string) ([]netip.Addr, error) {
		return proxy.LookupOutside(ctx, name, true)
	})}
	netUp = true
	log.Printf("app: server %q at %s, %d connections over %s, %d call(s), DION %v", st.ServerName, st.PeerAddress, st.NumConns,
		map[bool]string{true: "udp", false: "tcp"}[st.UseUDP], len(st.VKLinks), st.dionRoom != "")
	go func() {
		if err := p.Start(); err != nil {
			log.Printf("proxy: %v", err)
		}
	}()
	raw, _ := json.Marshal(map[string]any{"server": st.ServerName, "mode": map[bool]string{true: "SRTP-WRAP-A", false: "SRTP"}[st.UseWrapA]})
	return string(raw), nil
}

// installID is this install's WRAP-A device id, minted once into dataDir (the
// iOS app's wrapADeviceID). A file that cannot be written leaves a session id.
func installID(dataDir string) string {
	path := filepath.Join(dataDir, "wrap-a-device-id")
	if raw, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(raw)) != "" {
		return strings.TrimSpace(string(raw))
	}
	id := uuid.New().String()
	if err := os.WriteFile(path, []byte(id), 0o600); err != nil {
		log.Printf("app: WRAP-A device id not saved: %v", err)
	}
	return id
}

// Provision returns the tunnel's network settings as JSON {"address" (CIDR),
// "dns":[…],"mtu"}, after WaitReady: the server's entry for SRTP; for WRAP-A
// what the server minted via GETCONF, waited for up to timeoutMs — the user's
// own MTU outranks the server's, as on iOS.
func Provision(timeoutMs int) (string, error) {
	mu.Lock()
	t := cur
	mu.Unlock()
	if t == nil {
		return "", errors.New("not started")
	}
	out := map[string]any{"address": t.st.TunnelAddress, "dns": t.st.DNSServers, "mtu": t.st.MTU}
	if t.st.UseWrapA {
		prov, err := t.p.WaitWrapAProvision(time.Duration(timeoutMs) * time.Millisecond)
		if err != nil {
			return "", fmt.Errorf("сервер WRAP-A не выдал настройки WireGuard (%v): проверьте пароль сервера", err)
		}
		if ip, _, err := net.ParseCIDR(prov.Address); err != nil || ip.To4() == nil {
			return "", fmt.Errorf("сервер WRAP-A выдал адрес туннеля не в виде IPv4/маска")
		}
		dns := splitDNS(prov.DNS)
		if len(dns) == 0 {
			dns = []string{"1.1.1.1"}
		}
		mtu := t.st.MTU
		if !t.st.MTUExplicit && prov.MTU > 0 {
			mtu = min(max(prov.MTU, 1000), 1400)
		}
		out = map[string]any{"address": prov.Address, "dns": dns, "mtu": mtu}
		mu.Lock()
		t.prov = prov
		mu.Unlock()
		log.Printf("app: WRAP-A provisioned: address %s, dns %v, mtu %d", prov.Address, dns, mtu)
	}
	out["dns"] = t.sites.Servers(out["dns"].([]string))
	raw, _ := json.Marshal(out)
	return string(raw), nil
}

// WaitReady blocks up to timeoutMs for the first TURN session: true once one
// is up, false on the timeout (the proxy's watchdog keeps retrying), an error
// for what no retry mends (the console's waitFirstSession).
func WaitReady(timeoutMs int) (bool, error) {
	p := running()
	if p == nil {
		return false, errors.New("not started")
	}
	deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
	boot := make(chan error, 1)
	go func() { boot <- p.WaitBootstrap(time.Until(deadline)) }()
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for {
		if p.Stopped() {
			return false, errors.New("stopped")
		}
		if p.GetStats().ActiveConns > 0 {
			return true, nil
		}
		select {
		case err := <-boot:
			boot = nil // answered once; the stats poll carries on
			if err == nil {
				continue
			}
			if strings.HasPrefix(err.Error(), "resolve peer") {
				return false, fmt.Errorf("адрес сервера не находится: %v", err)
			}
			if strings.HasPrefix(err.Error(), "WRAP-A DTLS: ") { // the relay is fine, the server never answered: it drops what it cannot decrypt
				return false, errors.New("сервер не отвечает (все попытки за ~4 мин). Чаще всего это неверный пароль сервера или адрес: проверьте их в настройках сервера")
			}
			log.Printf("proxy: %v — its watchdog retries", err)
		case <-tick.C:
		}
		if time.Now().After(deadline) {
			return false, nil
		}
	}
}

// Attach takes ownership of the VpnService TUN descriptor (detachFd) and
// brings WireGuard up over the proxy.
func Attach(fd int) error {
	return attach(func() (tun.Device, error) { return openTUN(fd) })
}

func attach(open func() (tun.Device, error)) error {
	mu.Lock()
	defer mu.Unlock()
	if cur == nil {
		return errors.New("not started")
	}
	if cur.dev != nil {
		return errors.New("already attached")
	}
	uapi := cur.st.uapi(keepalive)
	if cur.st.UseWrapA {
		if cur.prov == nil {
			return errors.New("WRAP-A: no provision yet (Provision first)")
		}
		uapi = cur.prov.UAPIConfig()
	}
	tdev, err := open()
	if err != nil {
		return fmt.Errorf("tun: %w", err)
	}
	wrapped, err := cur.sites.Wrap(tdev)
	if err != nil {
		tdev.Close()
		return fmt.Errorf("tun: %w", err)
	}
	tdev = wrapped
	logger := &device.Logger{
		Verbosef: device.DiscardLogf,
		Errorf:   func(f string, a ...any) { log.Printf("(wireguard) ERROR: "+f, a...) },
	}
	dev := device.NewDevice(cur.p.WrapTUN(tdev), turnbind.NewTURNBind(cur.p), logger)
	if err := dev.IpcSet(uapi); err != nil {
		dev.Close()
		return fmt.Errorf("wireguard: %v", err)
	}
	if err := dev.Up(); err != nil {
		dev.Close()
		return fmt.Errorf("wireguard: %v", err)
	}
	cur.dev = dev
	log.Printf("tunnel: attached (%s)", map[bool]string{true: "WRAP-A", false: "SRTP"}[cur.st.UseWrapA])
	return nil
}

// Stop tears the tunnel down: the proxy first, the device second (the
// console's and wgTurnOff's order). A no-op when nothing runs.
func Stop() {
	mu.Lock()
	t := cur
	cur = nil
	if downStop != nil {
		close(downStop)
		downStop = nil
	}
	mu.Unlock()
	if t == nil {
		return
	}
	t.p.StopWithTimeout(2 * time.Second)
	if t.dev != nil {
		t.dev.Close()
	}
	log.Printf("stopped")
}

// Stats is the proxy's statistics as JSON ("{}" when nothing runs).
func Stats() string {
	p := running()
	if p == nil {
		return "{}"
	}
	raw, _ := json.Marshal(p.GetStats())
	return string(raw)
}

// NetworkChanged reports the default network: up=false when it is lost,
// up=true when one (new or another) is available. The console's tellPath.
func NetworkChanged(up bool) {
	p := running()
	mu.Lock()
	prev := netUp
	netUp = up
	if up && downStop != nil {
		close(downStop)
		downStop = nil
	}
	if !up && downStop == nil && p != nil {
		downStop = make(chan struct{})
		go holdWhileDown(p, downStop)
	}
	mu.Unlock()
	if p == nil {
		return
	}
	log.Printf("network: up=%v (was %v)", up, prev)
	switch {
	case !up && prev:
		p.OnPathChange()
		p.OnPathTransition() // at once: the change's own settle is ~0.5 s, holdWhileDown's first tick 2 s
	case !up:
		p.OnPathTransition()
	case prev: // one network replaced by another
		p.OnPathChange()
		p.OnPathUp()
	default: // back after "gone"
		proxy.RotateVKSessionClient()
		p.OnPathUp()
	}
}

// holdWhileDown keeps the pool from acquiring while there is no network: a
// session dialled then fails and burns a spare relay the next network needs.
// The console's monitor does this by telling the core "still gone"
// (OnPathTransition, a 5 s pause) at each poll; Android says "lost" once.
func holdWhileDown(p *proxy.Proxy, stop chan struct{}) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			if p.Stopped() {
				return
			}
			p.OnPathTransition()
		}
	}
}

// WakeHealthCheck is for the screen coming back on: a stale session is
// rebuilt at once instead of at the next failed write.
func WakeHealthCheck() {
	if p := running(); p != nil {
		p.WakeHealthCheck()
	}
}

func running() *proxy.Proxy {
	mu.Lock()
	defer mu.Unlock()
	if cur == nil {
		return nil
	}
	return cur.p
}
