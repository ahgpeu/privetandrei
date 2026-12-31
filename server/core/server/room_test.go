package server

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestServeRoom(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const at, link = "127.0.0.1:46001", "https://dion.vc/event/room"
	go serveRoom(ctx, at, link)
	ask := func(from, msg string) string {
		a, _ := net.ResolveUDPAddr("udp4", from)
		to, _ := net.ResolveUDPAddr("udp4", at)
		c, err := net.DialUDP("udp4", a, to)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		buf := make([]byte, 200)
		for range 5 {
			_, _ = c.Write([]byte(msg))
			_ = c.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
			if n, err := c.Read(buf); err == nil {
				return string(buf[:n])
			}
			time.Sleep(20 * time.Millisecond)
		}
		return ""
	}
	if got := ask("127.0.0.7:0", roomAsk+"12345678"); got != roomAnswer+"12345678"+link {
		t.Errorf("a client got %q", got)
	}
	if got := ask("127.0.1.7:0", roomAsk+"12345678"); got != "" {
		t.Errorf("an address outside the VPN got %q", got)
	}
	if got := ask("127.0.0.7:0", "anything else, 20 b."); got != "" {
		t.Errorf("something that is no question got %q", got)
	}
}
