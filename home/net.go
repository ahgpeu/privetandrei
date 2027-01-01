// SPDX-License-Identifier: MIT

package main

// The way out for the phones: pkg/outside makes their connections anew by ordinary sockets
// of the PC, so to the home network the phone is the PC itself.

import (
	"errors"
	"net"
	"net/netip"
	"sync/atomic"

	"golang.zx2c4.com/wireguard/conn"

	"github.com/cacggghp/vk-turn-proxy/pkg/outside"
)

const tunMTU = 1280

type netTun struct {
	*outside.Stack
	lan   atomic.Bool                // the home network is open to the phones
	outer atomic.Pointer[netip.Addr] // the router's own outer address: its settings may answer there too
}

func newNetTun() (t *netTun, err error) {
	t = &netTun{}
	t.Stack, err = outside.NewStack(outside.Options{MTU: tunMTU, TCPBuffer: 8 << 20, UDPBuffer: 65535, Allowed: t.allowed})
	return t, err
}

var (
	sharedNAT = netip.MustParsePrefix("100.64.0.0/10")
	subnet    = netip.MustParsePrefix("10.77.0.0/24") // the phones
)

// allowed says whether a phone may go there. This PC's own insides never; the home network
// only when the owner has opened it.
func (t *netTun) allowed(to netip.AddrPort) bool {
	ip := to.Addr()
	if !ip.Is4() || ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() ||
		ip.As4()[0] == 0 || ip.As4()[0] >= 240 || subnet.Contains(ip) {
		return false
	}
	if o := t.outer.Load(); ip.IsPrivate() || sharedNAT.Contains(ip) || o != nil && *o == ip {
		return t.lan.Load()
	}
	return true
}

// loopback is WireGuard's socket: only this program's server speaks to it, so it is not
// offered to the network and Windows' firewall has nothing to ask.
type loopback struct{ c *net.UDPConn }

func (l *loopback) Open(port uint16) ([]conn.ReceiveFunc, uint16, error) {
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(port)})
	if err != nil {
		return nil, 0, err
	}
	_ = c.SetReadBuffer(4 << 20)
	_ = c.SetWriteBuffer(4 << 20)
	l.c = c
	return []conn.ReceiveFunc{func(bufs [][]byte, sizes []int, eps []conn.Endpoint) (int, error) {
		for {
			n, a, err := c.ReadFromUDPAddrPort(bufs[0])
			if err != nil {
				if errors.Is(err, net.ErrClosed) {
					return 0, err
				}
				continue // Windows reports a closed neighbour's port here
			}
			sizes[0], eps[0] = n, &conn.StdNetEndpoint{AddrPort: a}
			return 1, nil
		}
	}}, uint16(c.LocalAddr().(*net.UDPAddr).Port), nil
}

func (l *loopback) Close() error {
	if l.c == nil {
		return nil
	}
	return l.c.Close()
}

func (l *loopback) SetMark(uint32) error { return nil }
func (l *loopback) BatchSize() int       { return 1 }

func (l *loopback) Send(bufs [][]byte, ep conn.Endpoint) error {
	for _, b := range bufs {
		if _, err := l.c.WriteToUDPAddrPort(b, ep.(*conn.StdNetEndpoint).AddrPort); err != nil {
			return err
		}
	}
	return nil
}

func (l *loopback) ParseEndpoint(s string) (conn.Endpoint, error) {
	a, err := netip.ParseAddrPort(s)
	return &conn.StdNetEndpoint{AddrPort: a}, err
}
