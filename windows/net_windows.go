// SPDX-License-Identifier: MIT

package main

// What the app changes in Windows while the VPN is on. Everything goes away by itself when the
// process ends, however it ends: the adapter takes its routes and DNS with it, the firewall
// session is dynamic. Only the pins stay; they are written down and removed at the next start.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/tailscale/wf"
	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wireguard/tun"
	"golang.zx2c4.com/wireguard/windows/tunnel/winipcfg"

	"github.com/cacggghp/vk-turn-proxy/pkg/proxy"
)

const adapterName = "privet@ndrei"

var adapterGUID = windows.GUID{Data1: 0x5b1c0e6a, Data2: 0x2f47, Data3: 0x4d0e, Data4: [8]byte{0x9a, 0x31, 0x70, 0x72, 0x69, 0x76, 0x65, 0x74}}

type pin struct {
	LUID uint64       `json:"luid"`
	Dst  netip.Prefix `json:"dst"`
	Via  netip.Addr   `json:"via"`
}

func (p pin) remove() error {
	err := winipcfg.LUID(p.LUID).DeleteRoute(p.Dst, p.Via)
	if errors.Is(err, windows.ERROR_NOT_FOUND) || errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		return nil // went with its interface
	}
	return err
}

// router keeps the core's own traffic (VK, the relays, the DNS lookups behind them) on the
// physical network: each address gets a host route the moment the core is about to use it.
type router struct {
	journal string // the file that lists the pins

	mu     sync.Mutex
	on     bool
	tunnel uint64              // our adapter, 0 before it is made
	wanted map[netip.Addr]*pin // nil: a more specific route takes it past the tunnel anyway
	dns    []netip.Addr
	next   int
}

// newRouter takes back what a crashed run left and puts the core's sockets and lookups under
// this router. Once per process.
func newRouter(journal string) *router {
	r := &router{journal: journal, wanted: map[netip.Addr]*pin{}}
	if raw, err := os.ReadFile(journal); err == nil {
		var left []pin
		_ = json.Unmarshal(raw, &left)
		for _, p := range left {
			if err := p.remove(); err != nil {
				log.Printf("routes: %s left by the last run: %v", p.Dst, err)
			}
		}
		_ = os.Remove(journal)
	}
	proxy.SetDialHook(func(_, address string) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return nil
		}
		return r.ensure(ap.Addr().Unmap())
	})
	// The network's own DNS, not the tunnel's: with the tunnel's sessions dead the core must
	// still find VK to bring them back.
	net.DefaultResolver.PreferGo = true
	net.DefaultResolver.Dial = func(ctx context.Context, network, address string) (net.Conn, error) {
		if s, ok := r.pickDNS(); ok {
			if err := r.ensure(s); err != nil {
				return nil, err
			}
			address = netip.AddrPortFrom(s, 53).String()
		}
		var d net.Dialer
		return d.DialContext(ctx, network, address)
	}
	return r
}

func (r *router) pickDNS() (netip.Addr, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.on || len(r.dns) == 0 {
		return netip.Addr{}, false
	}
	r.next++
	return r.dns[r.next%len(r.dns)], true
}

func (r *router) ensure(ip netip.Addr) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.on || ip.IsLoopback() {
		return nil
	}
	if !ip.Is4() {
		return errors.New("IPv6 is off while the VPN is on")
	}
	if _, known := r.wanted[ip]; known {
		return nil
	}
	table, err := routeTable()
	if err != nil {
		return err
	}
	return r.pinLocked(table, ip)
}

func (r *router) pinLocked(table []route, ip netip.Addr) error {
	best, ok := bestRoute(table, ip, r.tunnel)
	if !ok {
		return errors.New("no network")
	}
	if !needsPin(best) {
		r.wanted[ip] = nil
		return nil
	}
	p := &pin{best.luid, netip.PrefixFrom(ip, 32), best.via}
	r.wanted[ip] = p
	r.saveLocked() // before the change: a crash in between leaves a line, not a route
	err := winipcfg.LUID(p.LUID).AddRoute(p.Dst, p.Via, 0)
	if err != nil && !errors.Is(err, windows.ERROR_OBJECT_ALREADY_EXISTS) {
		delete(r.wanted, ip)
		r.saveLocked()
		return fmt.Errorf("route to %s: %w", ip, err)
	}
	return nil
}

func (r *router) saveLocked() {
	list := []pin{}
	for _, p := range r.wanted {
		if p != nil {
			list = append(list, *p)
		}
	}
	raw, _ := json.Marshal(list)
	if err := os.WriteFile(r.journal, raw, 0o600); err != nil {
		log.Printf("routes: %v", err)
	}
}

func (r *router) start() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.on = true
	r.dns = nil
	if def, ok := defaultRoute(0); ok {
		r.dns = dnsOf(def.luid)
		log.Printf("routes: the network's gateway %s, DNS %v", def.via, r.dns)
	}
}

func (r *router) setTunnel(luid uint64) {
	r.mu.Lock()
	r.tunnel = luid
	r.mu.Unlock()
}

// moved points every pin at the network the computer is on now.
func (r *router) moved(def route) {
	dns := dnsOf(def.luid)
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.on {
		return
	}
	old := r.wanted
	r.dropLocked()
	r.dns = dns
	table, err := routeTable()
	if err != nil {
		log.Printf("routes: %v", err)
		return // each address is pinned again when it is next used
	}
	for ip := range old {
		if err := r.pinLocked(table, ip); err != nil {
			log.Printf("routes: %v", err)
		}
	}
}

func (r *router) stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.on, r.tunnel = false, 0
	r.dropLocked()
}

func (r *router) dropLocked() {
	for _, p := range r.wanted {
		if p != nil {
			if err := p.remove(); err != nil {
				log.Printf("routes: %s stays: %v", p.Dst, err)
			}
		}
	}
	r.wanted = map[netip.Addr]*pin{}
	r.saveLocked()
}

func routeTable() ([]route, error) {
	ifaces, err := winipcfg.GetIPInterfaceTable(windows.AF_INET)
	if err != nil {
		return nil, err
	}
	metric := map[winipcfg.LUID]uint32{}
	for i := range ifaces {
		if ifaces[i].Connected {
			metric[ifaces[i].InterfaceLUID] = ifaces[i].Metric
		}
	}
	rows, err := winipcfg.GetIPForwardTable2(windows.AF_INET)
	if err != nil {
		return nil, err
	}
	out := make([]route, 0, len(rows))
	for i := range rows {
		if m, up := metric[rows[i].InterfaceLUID]; up {
			out = append(out, route{uint64(rows[i].InterfaceLUID), rows[i].DestinationPrefix.Prefix(), rows[i].NextHop.Addr(), rows[i].Metric + m})
		}
	}
	return out, nil
}

// defaultRoute is the way to the internet without the VPN.
func defaultRoute(tunnel uint64) (route, bool) {
	table, err := routeTable()
	if err != nil {
		log.Printf("routes: %v", err)
		return route{}, false
	}
	var defaults []route
	for _, r := range table {
		if r.dst.Bits() == 0 {
			defaults = append(defaults, r)
		}
	}
	return bestRoute(defaults, netip.IPv4Unspecified(), tunnel)
}

func dnsOf(luid uint64) (out []netip.Addr) {
	list, err := winipcfg.LUID(luid).DNS()
	if err != nil {
		log.Printf("dns: %v", err)
	}
	for _, a := range list {
		if a = a.Unmap(); a.Is4() {
			out = append(out, a)
		}
	}
	if len(out) == 0 { // the network names IPv6 servers only, or none
		out = []netip.Addr{netip.AddrFrom4([4]byte{77, 88, 8, 8}), netip.AddrFrom4([4]byte{1, 1, 1, 1})}
	}
	return out
}

// networkID changes whenever the core's sockets would have to be made again.
func networkID(r route, up bool) string {
	if !up {
		return ""
	}
	id := []string{fmt.Sprint(r.luid), r.via.String()}
	if rows, err := winipcfg.GetUnicastIPAddressTable(windows.AF_INET); err == nil {
		for i := range rows {
			if uint64(rows[i].InterfaceLUID) == r.luid {
				id = append(id, rows[i].Address.Addr().String())
			}
		}
	}
	return strings.Join(id, " ")
}

const (
	netPoll = 2 * time.Second
	slept   = 10 * time.Second // a poll this late: the computer was asleep
)

// watch reports a changed network and a wake from sleep until ctx ends.
func (r *router) watch(ctx context.Context, changed func(up bool), woke func()) {
	r.mu.Lock()
	tunnel := r.tunnel
	r.mu.Unlock()
	id := networkID(defaultRoute(tunnel))
	last := time.Now().Round(0) // the wall clock
	t := time.NewTicker(netPoll)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		now := time.Now().Round(0)
		asleep := now.Sub(last) > netPoll+slept
		last = now
		r.mu.Lock()
		tunnel = r.tunnel
		r.mu.Unlock()
		def, up := defaultRoute(tunnel)
		if n := networkID(def, up); n != id {
			id = n
			if up {
				r.moved(def)
			}
			if ctx.Err() == nil {
				changed(up)
			}
		}
		if asleep && ctx.Err() == nil {
			woke()
		}
	}
}

// openAdapter makes the VPN's network adapter with its address and DNS, but no routes yet.
func openAdapter(address netip.Prefix, dns []netip.Addr, mtu int) (tun.Device, winipcfg.LUID, error) {
	tun.WintunTunnelType = adapterName
	tun.WintunStaticRequestedGUID = &adapterGUID
	dev, err := tun.CreateTUN(adapterName, mtu)
	if err != nil {
		return nil, 0, err
	}
	luid := winipcfg.LUID(dev.(*tun.NativeTun).LUID())
	err = func() error {
		if err := luid.SetIPAddressesForFamily(windows.AF_INET, []netip.Prefix{address}); err != nil {
			return fmt.Errorf("address: %w", err)
		}
		ipif, err := luid.IPInterface(windows.AF_INET)
		if err != nil {
			return err
		}
		ipif.RouterDiscoveryBehavior = winipcfg.RouterDiscoveryDisabled
		ipif.DadTransmits = 0
		ipif.NLMTU = uint32(mtu)
		ipif.UseAutomaticMetric = false
		ipif.Metric = 0
		if err := ipif.Set(); err != nil {
			return fmt.Errorf("mtu: %w", err)
		}
		if err := luid.SetDNS(windows.AF_INET, dns, nil); err != nil {
			return fmt.Errorf("dns: %w", err)
		}
		return nil
	}()
	if err != nil {
		_ = dev.Close()
		return nil, 0, err
	}
	return dev, luid, nil
}

// routeAll sends the internet into the tunnel: two halves that win over the default route
// without touching it. Not SetRoutesForFamily: it first deletes the routes Windows made for the
// address, and fails on one that went together with another.
func routeAll(luid winipcfg.LUID) error {
	for _, half := range []string{"0.0.0.0/1", "128.0.0.0/1"} {
		err := luid.AddRoute(netip.MustParsePrefix(half), netip.IPv4Unspecified(), 0)
		if err != nil && !errors.Is(err, windows.ERROR_OBJECT_ALREADY_EXISTS) {
			return fmt.Errorf("%s: %w", half, err)
		}
	}
	return nil
}

// longPath undoes C:\Users\RUNNER~1: the firewall knows a program by its full path only, and
// the rule that lets this one out would match nothing.
func longPath(path string) string {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return path
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	if n, err := windows.GetLongPathName(p, &buf[0], uint32(len(buf))); err != nil || n == 0 || int(n) > len(buf) {
		return path
	}
	return windows.UTF16ToString(buf)
}

// guard lets out only this app, the tunnel and the home network, and DNS through the tunnel
// alone: Windows asks every network's DNS server at once, and connections made before the VPN
// would go on past it. IPv6 has no way through the tunnel, so it is closed.
func guard(luid winipcfg.LUID) (*wf.Session, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	app, err := wf.AppID(longPath(exe))
	if err != nil {
		return nil, fmt.Errorf("app id: %w", err)
	}
	s, err := wf.New(&wf.Options{Name: adapterName, Dynamic: true})
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*wf.Session, error) { _ = s.Close(); return nil, err }
	guid, err := windows.GenerateGUID()
	if err != nil {
		return fail(err)
	}
	sub := wf.SublayerID(guid)
	if err := s.AddSublayer(&wf.Sublayer{ID: sub, Name: adapterName, Weight: 0xffff}); err != nil {
		return fail(err)
	}
	is := func(f wf.FieldID, v any) *wf.Match { return &wf.Match{Field: f, Op: wf.MatchTypeEqual, Value: v} }
	nets := func(list ...string) (out []*wf.Match) { // conditions on one field are alternatives
		for _, n := range list {
			out = append(out, is(wf.FieldIPRemoteAddress, netip.MustParsePrefix(n)))
		}
		return out
	}
	dns := []*wf.Match{is(wf.FieldIPProtocol, wf.IPProtoUDP), is(wf.FieldIPProtocol, wf.IPProtoTCP), is(wf.FieldIPRemotePort, uint16(53))}
	loopback := []*wf.Match{{Field: wf.FieldFlags, Op: wf.MatchTypeFlagsAllSet, Value: wf.ConditionFlagIsLoopback}}
	v4, v6 := wf.LayerALEAuthConnectV4, wf.LayerALEAuthConnectV6
	for _, rule := range []struct {
		name   string
		layer  wf.LayerID
		weight uint64
		action wf.Action
		when   []*wf.Match
	}{
		{"app", v4, 40, wf.ActionPermit, []*wf.Match{is(wf.FieldALEAppID, app)}},
		{"loopback", v4, 40, wf.ActionPermit, loopback},
		{"tunnel", v4, 30, wf.ActionPermit, []*wf.Match{is(wf.FieldIPLocalInterface, uint64(luid))}},
		{"other DNS", v4, 20, wf.ActionBlock, dns},
		{"home network", v4, 10, wf.ActionPermit, nets("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "224.0.0.0/4", "255.255.255.255/32")},
		{"the rest", v4, 0, wf.ActionBlock, nil},
		{"loopback6", v6, 40, wf.ActionPermit, loopback},
		{"other DNS6", v6, 20, wf.ActionBlock, dns},
		{"home network6", v6, 10, wf.ActionPermit, nets("fe80::/10", "ff00::/8")},
		{"the rest6", v6, 0, wf.ActionBlock, nil},
	} {
		id, err := windows.GenerateGUID()
		if err != nil {
			return fail(err)
		}
		if err := s.AddRule(&wf.Rule{ID: wf.RuleID(id), Name: adapterName + ": " + rule.name, Layer: rule.layer, Sublayer: sub,
			Weight: rule.weight, Conditions: rule.when, Action: rule.action}); err != nil {
			return fail(fmt.Errorf("%s: %w", rule.name, err))
		}
	}
	return s, nil
}
