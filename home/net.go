// SPDX-License-Identifier: MIT

package main

// The way out for the phones: WireGuard's packets end in a network stack inside this program,
// and every connection in them is made anew by an ordinary socket of the PC. So neither
// Windows' NAT nor a driver nor an administrator is needed, and to the home network the phone
// is the PC itself.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/tun"
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/icmp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
	"gvisor.dev/gvisor/pkg/waiter"
)

const tunMTU = 1280

// netTun is WireGuard's network device and the stack behind it.
type netTun struct {
	ep     *channel.Endpoint
	stack  *stack.Stack
	events chan tun.Event
	ctx    context.Context // ended by Close
	cancel context.CancelFunc
	once   sync.Once

	lan   atomic.Bool                // the home network is open to the phones
	outer atomic.Pointer[netip.Addr] // the router's own outer address: its settings may answer there too
}

func newNetTun() (*netTun, error) {
	t := &netTun{
		ep: channel.New(1024, tunMTU, ""),
		stack: stack.New(stack.Options{
			NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol},
			TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol, icmp.NewProtocol4},
		}),
		events: make(chan tun.Event, 1),
	}
	t.ctx, t.cancel = context.WithCancel(context.Background())
	sack := tcpip.TCPSACKEnabled(true)
	rcv := tcpip.TCPReceiveBufferSizeRangeOption{Min: tcp.MinBufferSize, Default: tcp.DefaultReceiveBufferSize, Max: 8 << 20}
	snd := tcpip.TCPSendBufferSizeRangeOption{Min: tcp.MinBufferSize, Default: tcp.DefaultSendBufferSize, Max: 8 << 20}
	for _, o := range []tcpip.SettableTransportProtocolOption{&sack, &rcv, &snd} {
		if err := t.stack.SetTransportProtocolOption(tcp.ProtocolNumber, o); err != nil {
			return nil, fmt.Errorf("TCP: %v", err)
		}
	}
	if err := t.stack.CreateNIC(1, t.ep); err != nil {
		return nil, fmt.Errorf("NIC: %v", err)
	}
	// every address is ours to answer for
	if err := t.stack.SetPromiscuousMode(1, true); err != nil {
		return nil, fmt.Errorf("NIC: %v", err)
	}
	if err := t.stack.SetSpoofing(1, true); err != nil {
		return nil, fmt.Errorf("NIC: %v", err)
	}
	t.stack.SetRouteTable([]tcpip.Route{{Destination: header.IPv4EmptySubnet, NIC: 1}})
	t.stack.SetTransportProtocolHandler(tcp.ProtocolNumber, tcp.NewForwarder(t.stack, 0, 2048, t.tcp).HandlePacket)
	t.stack.SetTransportProtocolHandler(udp.ProtocolNumber, udp.NewForwarder(t.stack, t.udp).HandlePacket)
	t.events <- tun.EventUp
	return t, nil
}

func (t *netTun) File() *os.File           { return nil }
func (t *netTun) Name() (string, error)    { return "home", nil }
func (t *netTun) MTU() (int, error)        { return tunMTU, nil }
func (t *netTun) Events() <-chan tun.Event { return t.events }
func (t *netTun) BatchSize() int           { return 1 }

func (t *netTun) Close() error {
	t.once.Do(func() {
		t.cancel()
		close(t.events)
		t.ep.Close()
		t.stack.Close()
	})
	return nil
}

func (t *netTun) Read(bufs [][]byte, sizes []int, offset int) (int, error) {
	p := t.ep.ReadContext(t.ctx)
	if p == nil {
		return 0, os.ErrClosed
	}
	defer p.DecRef()
	v := p.ToView()
	defer v.Release()
	n, err := v.Read(bufs[0][offset:])
	sizes[0] = n
	return 1, err
}

func (t *netTun) Write(bufs [][]byte, offset int) (int, error) {
	for _, b := range bufs {
		if b = b[offset:]; len(b) == 0 || b[0]>>4 != 4 {
			continue
		}
		p := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(b)})
		t.ep.InjectInbound(header.IPv4ProtocolNumber, p)
		p.DecRef()
	}
	return len(bufs), nil
}

var (
	sharedNAT = netip.MustParsePrefix("100.64.0.0/10")
	subnet    = netip.MustParsePrefix("10.77.0.0/24") // the phones
)

// allowed says whether a phone may go there. This PC's own insides never; the home network
// only when the owner has opened it.
func (t *netTun) allowed(a tcpip.Address) bool {
	ip, ok := netip.AddrFromSlice(a.AsSlice())
	if !ok || !ip.Is4() || ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() ||
		ip.As4()[0] == 0 || ip.As4()[0] >= 240 || subnet.Contains(ip) {
		return false
	}
	if o := t.outer.Load(); ip.IsPrivate() || sharedNAT.Contains(ip) || o != nil && *o == ip {
		return t.lan.Load()
	}
	return true
}

func hostPort(a tcpip.Address, port uint16) string {
	return net.JoinHostPort(a.String(), fmt.Sprint(port))
}

func (t *netTun) tcp(r *tcp.ForwarderRequest) {
	id := r.ID()
	if !t.allowed(id.LocalAddress) {
		r.Complete(true)
		return
	}
	out, err := net.DialTimeout("tcp4", hostPort(id.LocalAddress, id.LocalPort), 15*time.Second)
	if err != nil {
		r.Complete(true)
		return
	}
	var wq waiter.Queue
	ep, terr := r.CreateEndpoint(&wq)
	if terr != nil {
		r.Complete(true)
		_ = out.Close()
		return
	}
	r.Complete(false)
	ep.SocketOptions().SetKeepAlive(true) // a phone that vanished leaves nothing behind
	in := gonet.NewTCPConn(&wq, ep)
	var wg sync.WaitGroup
	pipe := func(to, from net.Conn) {
		defer wg.Done()
		_, err := io.Copy(to, from)
		if c, ok := to.(interface{ CloseWrite() error }); ok && err == nil {
			_ = c.CloseWrite()
			return
		}
		_ = to.Close()
		_ = from.Close()
	}
	wg.Add(2)
	go pipe(out, in)
	go pipe(in, out)
	wg.Wait()
	_ = in.Close()
	_ = out.Close()
}

func (t *netTun) udp(r *udp.ForwarderRequest) {
	id := r.ID()
	if !t.allowed(id.LocalAddress) {
		return
	}
	var wq waiter.Queue
	ep, terr := r.CreateEndpoint(&wq)
	if terr != nil {
		return
	}
	in := gonet.NewUDPConn(&wq, ep)
	go func() {
		defer in.Close()
		out, err := net.Dial("udp4", hostPort(id.LocalAddress, id.LocalPort))
		if err != nil {
			return
		}
		defer out.Close()
		idle := 2 * time.Minute
		if id.LocalPort == 53 {
			idle = 15 * time.Second
		}
		var last atomic.Int64
		last.Store(time.Now().UnixNano())
		pipe := func(to, from net.Conn) {
			buf := make([]byte, 65535)
			for {
				_ = from.SetReadDeadline(time.Now().Add(idle))
				n, err := from.Read(buf)
				if err != nil {
					var ne net.Error
					if errors.As(err, &ne) && ne.Timeout() && time.Since(time.Unix(0, last.Load())) < idle {
						continue // the other direction is busy
					}
					break
				}
				last.Store(time.Now().UnixNano())
				if _, err := to.Write(buf[:n]); err != nil {
					break
				}
			}
			_ = in.Close()
			_ = out.Close()
		}
		go pipe(in, out)
		pipe(out, in)
	}()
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
