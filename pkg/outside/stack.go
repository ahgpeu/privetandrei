// SPDX-License-Identifier: MIT

// Package outside lets a tunnel's traffic out through this device's own sockets.
package outside

// WireGuard's packets end in a network stack inside this process, and every connection in
// them is made anew by an ordinary socket: no NAT of the system's, no driver, no
// administrator. The home program lets the phones out this way; on the phones the sites
// that go past the VPN do (sites.go).

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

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

type Options struct {
	MTU       int
	TCPBuffer int                       // the most a connection holds each way
	UDPBuffer int                       // the longest datagram
	Allowed   func(netip.AddrPort) bool // where connections may go; anything else is refused
	DialFor   time.Duration             // how long a connection is tried; 0 = 15 seconds
	Silent    func(netip.Addr)          // told of an address that does not let a connection in, which is then left unanswered; nil = it is refused
}

// Stack is a network device whose other end is this process's own sockets.
type Stack struct {
	o      Options
	ep     *channel.Endpoint
	stack  *stack.Stack
	events chan tun.Event
	ctx    context.Context // ended by Close
	cancel context.CancelFunc
	once   sync.Once
}

func NewStack(o Options) (*Stack, error) {
	t := &Stack{
		o:  o,
		ep: channel.New(1024, uint32(o.MTU), ""),
		stack: stack.New(stack.Options{
			NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol},
			TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol, icmp.NewProtocol4},
		}),
		events: make(chan tun.Event, 1),
	}
	t.ctx, t.cancel = context.WithCancel(context.Background())
	sack := tcpip.TCPSACKEnabled(true)
	rcv := tcpip.TCPReceiveBufferSizeRangeOption{Min: tcp.MinBufferSize, Default: min(tcp.DefaultReceiveBufferSize, o.TCPBuffer), Max: o.TCPBuffer}
	snd := tcpip.TCPSendBufferSizeRangeOption{Min: tcp.MinBufferSize, Default: min(tcp.DefaultSendBufferSize, o.TCPBuffer), Max: o.TCPBuffer}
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

func (t *Stack) File() *os.File           { return nil }
func (t *Stack) Name() (string, error)    { return "outside", nil }
func (t *Stack) MTU() (int, error)        { return t.o.MTU, nil }
func (t *Stack) Events() <-chan tun.Event { return t.events }
func (t *Stack) BatchSize() int           { return 1 }

func (t *Stack) Close() error {
	t.once.Do(func() {
		t.cancel()
		close(t.events)
		t.ep.Close()
		t.stack.Close()
	})
	return nil
}

func (t *Stack) Read(bufs [][]byte, sizes []int, offset int) (int, error) {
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

func (t *Stack) Write(bufs [][]byte, offset int) (int, error) {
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

func (t *Stack) allowed(id stack.TransportEndpointID) bool {
	ip, ok := netip.AddrFromSlice(id.LocalAddress.AsSlice())
	return ok && t.o.Allowed(netip.AddrPortFrom(ip, id.LocalPort))
}

func hostPort(a tcpip.Address, port uint16) string {
	return net.JoinHostPort(a.String(), fmt.Sprint(port))
}

var dial = net.DialTimeout // a test's own

func (t *Stack) tcp(r *tcp.ForwarderRequest) {
	id := r.ID()
	if !t.allowed(id) {
		r.Complete(true)
		return
	}
	out, err := dial("tcp4", hostPort(id.LocalAddress, id.LocalPort), cmp.Or(t.o.DialFor, 15*time.Second))
	if err != nil {
		var ne net.Error
		// not when the phone itself has no network: that says nothing about the address
		silent := t.o.Silent != nil && (errors.As(err, &ne) && ne.Timeout() || errors.Is(err, syscall.ECONNREFUSED) ||
			errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EHOSTUNREACH)) // the last is also what a filter's ICMP makes
		if silent {
			t.o.Silent(netip.AddrFrom4(id.LocalAddress.As4()))
		}
		r.Complete(!silent)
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
		// the wrappers keep io.Copy from taking 32 KB each way for as long as the connection is open
		_, err := io.CopyBuffer(struct{ io.Writer }{to}, struct{ io.Reader }{from}, make([]byte, 8<<10))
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

func (t *Stack) udp(r *udp.ForwarderRequest) {
	id := r.ID()
	if !t.allowed(id) {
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
			buf := make([]byte, t.o.UDPBuffer)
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
