package proxy

import (
	"net"
	"testing"
	"time"
)

// A peer that stops reading must block the writer soon, or the connection goes
// on swallowing packets the other ones could have delivered.
func TestStalledRelayBlocksItsWriter(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("no loopback TCP: %v", err)
	}
	defer ln.Close()
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	peer, err := ln.Accept() // accepted, never read
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	peer.(*net.TCPConn).SetReadBuffer(16 << 10)

	boundSendBuffer(c)
	c.SetWriteDeadline(time.Now().Add(500 * time.Millisecond))
	total, pkt := 0, make([]byte, 1300)
	for {
		n, err := c.Write(pkt)
		total += n
		if err != nil {
			break
		}
		if total > 1<<20 {
			t.Fatalf("a stalled connection took %d KiB without blocking", total>>10)
		}
	}
	t.Logf("blocked after %d KiB", total>>10)
}
