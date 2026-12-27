package proxy

import (
	"errors"
	"net"
	"os"
	"testing"
	"time"
)

func TestAnUnansweredTunnelIsAsked(t *testing.T) {
	const start = int64(1_000_000)
	for _, c := range []struct {
		name string
		size int
		recv func(sec int64) bool // was something heard in this second
		secs int64
		want uint64
	}{
		{"silence", 148, func(int64) bool { return false }, 9, 0},
		{"silence for long", 148, func(int64) bool { return false }, 11, 1},
		{"asked again, not at every packet", 148, func(int64) bool { return false }, 75, 3},
		{"answers", 148, func(int64) bool { return true }, 100, 0},
		{"an answer now and then", 1300, func(s int64) bool { return s%9 == 0 }, 100, 0},
		{"keepalives alone", 32, func(int64) bool { return false }, 100, 0},
	} {
		p := &Proxy{wakeCh: make(chan struct{})}
		p.serverProbeable.Store(true)
		p.activeConns.Store(30)
		p.lastRecvTime.Store(start - 1)
		for s := int64(0); s < c.secs; s++ {
			p.askIfUnanswered(c.size, start+s)
			if c.recv(s) {
				p.lastRecvTime.Store(start + s)
			}
		}
		if got := p.wakeEpoch.Load(); got != c.want {
			t.Errorf("%s: asked %d times, want %d", c.name, got, c.want)
		}
	}
	p := &Proxy{wakeCh: make(chan struct{})} // a server that echoes nothing cannot be asked
	p.activeConns.Store(30)
	for s := int64(0); s < 100; s++ {
		p.askIfUnanswered(148, start+s)
	}
	if p.wakeEpoch.Load() != 0 {
		t.Error("asked a server that does not echo")
	}
}

// overTCP is the SRTP layer over a relay socket, reduced to its write.
type overTCP struct{ net.Conn }

func (o overTCP) SetWriteDeadline(time.Time) error { return nil } // as srtpwrap's: it does nothing

type tcpPacketConn struct {
	net.PacketConn
	c net.Conn
}

func (t tcpPacketConn) SetWriteDeadline(d time.Time) error { return t.c.SetWriteDeadline(d) }

// A relay that takes no more bytes ends the write, a write that went through
// leaves no deadline behind, and the teardown's own is not moved.
func TestAWriteIntoADeadRelayEnds(t *testing.T) {
	old := srtpWriteBudget
	srtpWriteBudget = 200 * time.Millisecond
	defer func() { srtpWriteBudget = old }()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	peer, err := l.Accept() // never reads
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	s := &srtpSessionConn{Conn: overTCP{c}, ctlConn: tcpPacketConn{c: c}}
	if _, err := s.Write([]byte("one")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if _, err := c.Write([]byte("a refresh")); err != nil {
		t.Fatalf("a stale deadline stayed on the shared socket: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		for {
			if _, err := s.Write(make([]byte, 64<<10)); err != nil {
				done <- err
				return
			}
		}
	}()
	select {
	case err := <-done:
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the write is still standing")
	}
	s.closing = true
	_ = c.SetWriteDeadline(time.Now().Add(-time.Second)) // the teardown's
	s.armWrite(time.Time{})
	if _, err := c.Write([]byte("x")); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("the teardown's deadline was moved: %v", err)
	}
}
