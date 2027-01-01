// SPDX-License-Identifier: MIT

package proxy

// Names where the network's own DNS does not know them. An operator, a router or a filter
// that does not answer for the services' names left the tunnel without a start: every
// request went to the system's resolver alone. Now a name it does not find, or finds at an
// address nobody can have, is asked of public servers directly.

import (
	"context"
	"errors"
	"log"
	"net"
	"net/netip"
	"sync"
	"time"
)

const (
	systemDNSFor = 3 * time.Second  // the session clients' requests have 10-20 s for everything
	spareDNSFor  = 2 * time.Second  // each public server
	spareKept    = 10 * time.Minute // a found address; then the system is asked again
)

var (
	spareServers = []string{"77.88.8.8:53", "1.1.1.1:53"}

	systemDNS = func(ctx context.Context, network, name string) ([]netip.Addr, error) { // tests swap these
		return net.DefaultResolver.LookupNetIP(ctx, network, name)
	}
	publicDNS = func(ctx context.Context, server, name string) ([]netip.Addr, error) {
		r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			d := vkDiagDialer()
			return d.DialContext(ctx, network, server)
		}}
		return r.LookupNetIP(ctx, "ip4", name)
	}

	spareMu    sync.Mutex
	spareFound = map[string]spareEntry{}
)

type spareEntry struct {
	ips   []netip.Addr
	until time.Time
}

// reachable drops what a filter answers with instead of the address: 0.0.0.0, 127.0.0.1, the home network's.
func reachable(ips []netip.Addr) (out []netip.Addr) {
	for _, ip := range ips {
		if ip = ip.Unmap(); ip.IsGlobalUnicast() && !ip.IsPrivate() {
			out = append(out, ip)
		}
	}
	return out
}

// askSpare is the public servers' answer, IPv4, the first that gives one.
func askSpare(ctx context.Context, name string) ([]netip.Addr, error) {
	err := errors.New("no public DNS server answered")
	for _, server := range spareServers {
		each, cancel := context.WithTimeout(ctx, spareDNSFor)
		ips, e := publicDNS(each, server, name)
		cancel()
		if ips = reachable(ips); len(ips) > 0 {
			return ips, nil
		}
		if e != nil {
			err = e
		}
	}
	return nil, err
}

// LookupOutside finds a name's IPv4 addresses past the tunnel: the system's resolver first when
// system is set (on iOS, inside the tunnel's own process, it would ask the tunnel), then public servers.
func LookupOutside(ctx context.Context, name string, system bool) ([]netip.Addr, error) {
	if system {
		own, cancel := context.WithTimeout(ctx, systemDNSFor)
		ips, _ := systemDNS(own, "ip4", name)
		cancel()
		if ips = reachable(ips); len(ips) > 0 {
			return ips, nil
		}
	}
	return askSpare(ctx, name)
}

// spareFor is nil when the system knows the name, or nobody does: the name is dialled then.
func spareFor(ctx context.Context, name string) []netip.Addr {
	spareMu.Lock()
	kept := spareFound[name]
	spareMu.Unlock()
	if time.Now().Before(kept.until) {
		return kept.ips
	}
	own, cancel := context.WithTimeout(ctx, systemDNSFor)
	ips, err := systemDNS(own, "ip", name) // with IPv6: a network may have nothing else
	cancel()
	if len(reachable(ips)) > 0 || ctx.Err() != nil {
		return nil
	}
	found, _ := askSpare(ctx, name)
	if len(found) == 0 {
		return nil
	}
	log.Printf("names: this network's DNS does not give %s (%v): taken from a public server", name, err)
	spareMu.Lock()
	spareFound[name] = spareEntry{found, time.Now().Add(spareKept)}
	spareMu.Unlock()
	return found
}

// namedOrSpare dials a name as named does, by its address from a public server where the system has none.
func namedOrSpare(named net.Dialer) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil || net.ParseIP(host) != nil || host == "localhost" {
			return named.DialContext(ctx, network, addr)
		}
		for _, ip := range spareFor(ctx, host) {
			conn, err := named.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
			if ctx.Err() != nil {
				return nil, err
			}
		}
		return named.DialContext(ctx, network, addr)
	}
}
