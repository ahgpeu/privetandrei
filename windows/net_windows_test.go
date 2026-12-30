// SPDX-License-Identifier: MIT

package main

// The network part on a real Windows, with no server: an adapter nobody answers behind.
// Needs an administrator and takes the machine offline for half a minute:
//
//	set PRIVET_NET_TEST=1 && go test -run TestWindowsNetwork -v .

import (
	"context"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWindowsNetwork(t *testing.T) {
	if os.Getenv("PRIVET_NET_TEST") == "" {
		t.Skip("PRIVET_NET_TEST is not set")
	}
	exe, err := os.Executable() // where the driver library is looked for
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(exe), "wintun.dll"), wintunDLL, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("started as %s, in full %s", exe, longPath(exe))
	journal := filepath.Join(t.TempDir(), "routes.json")
	r := newRouter(journal)
	defer func() { net.DefaultResolver.PreferGo, net.DefaultResolver.Dial = false, nil }()
	def, ok := defaultRoute(0)
	if !ok {
		t.Fatal("no default route")
	}
	t.Logf("default route %+v, DNS %v", def, dnsOf(def.luid))
	pins := func() (n int) {
		table, err := routeTable()
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range table {
			if x.luid == def.luid && x.dst.Bits() == 32 && x.via == def.via && x.via.IsValid() && !x.via.IsUnspecified() {
				n++
			}
		}
		return n
	}
	before := pins()

	r.start()
	defer r.stop()
	lookup := func() netip.Addr {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", "github.com")
		if err != nil {
			t.Fatalf("the core's own lookup: %v", err)
		}
		return ips[0].Unmap()
	}
	own := func(ip netip.Addr) error { // as the core dials: the hook, then the socket
		if err := r.ensure(ip); err != nil {
			return err
		}
		c, err := net.DialTimeout("tcp4", netip.AddrPortFrom(ip, 443).String(), 6*time.Second)
		if err == nil {
			_ = c.Close()
		}
		return err
	}
	other := func(name string, args ...string) error { return exec.Command(name, args...).Run() }
	curl := func(ip netip.Addr) error {
		return other("curl.exe", "-4", "-s", "-m", "6", "-o", "NUL", "--resolve", "github.com:443:"+ip.String(), "https://github.com/")
	}
	ip := lookup()
	if err := own(ip); err != nil {
		t.Fatalf("before the tunnel: %v", err)
	}
	if err := curl(ip); err != nil {
		t.Fatalf("another program before the tunnel: %v", err)
	}
	if pins() <= before {
		t.Error("no host route was made")
	}

	dev, luid, err := openAdapter(netip.MustParsePrefix("10.77.0.2/24"), []netip.Addr{netip.MustParseAddr("10.77.0.1")}, 1280)
	if err != nil {
		t.Fatalf("adapter: %v", err)
	}
	defer dev.Close()
	r.setTunnel(uint64(luid))
	wall, err := guard(luid)
	if err != nil {
		t.Fatalf("firewall: %v", err)
	}
	defer wall.Close()
	if err := routeAll(luid); err != nil {
		t.Fatalf("routes: %v", err)
	}
	time.Sleep(time.Second)

	if now, ok := defaultRoute(uint64(luid)); !ok || now.luid != def.luid || now.via != def.via {
		t.Errorf("the way without the VPN is lost: %+v ok=%v", now, ok)
	}
	if err := own(ip); err != nil {
		t.Errorf("the core cannot get past the tunnel: %v", err)
	}
	if fresh := lookup(); own(fresh) != nil {
		t.Error("the core cannot reach a new address")
	}
	if curl(ip) == nil {
		t.Error("LEAK: another program used the core's host route")
	}
	if other("curl.exe", "-4", "-s", "-m", "6", "-o", "NUL", "https://1.0.0.1/") == nil {
		t.Error("LEAK: another program reached the internet with a dead tunnel")
	}
	if out, _ := exec.Command("nslookup", "-timeout=2", "-retry=1", "github.com", dnsOf(def.luid)[0].String()).CombinedOutput(); strings.Contains(string(out), ip.String()) {
		t.Errorf("LEAK: another program asked the network's DNS: %s", out)
	}
	r.moved(def)
	if err := own(ip); err != nil {
		t.Errorf("after a network change: %v", err)
	}

	_ = dev.Close()
	_ = wall.Close()
	r.stop()
	if n := pins(); n != before {
		t.Errorf("%d host routes left, %d before", n, before)
	}
	for i := 0; ; i++ { // Windows takes a moment to notice its DNS is back
		if err := other("curl.exe", "-4", "-s", "-m", "6", "-o", "NUL", "https://github.com/"); err == nil {
			break
		} else if i == 5 {
			t.Fatalf("the internet did not come back: %v", err)
		}
		time.Sleep(time.Second)
	}

	// A crashed run's routes go at the next start.
	r.start()
	if err := own(ip); err != nil {
		t.Fatal(err)
	}
	newRouter(journal)
	if n := pins(); n != before {
		t.Errorf("after a crash: %d host routes left, %d before", n, before)
	}
}
