package server

// The DION room of the apps' second way to this server. It is kept here alone:
// an app asks for it inside the VPN, so only a client whose WireGuard key this
// server knows gets it. The apps' half is pkg/proxy/room.go.

import (
	"bytes"
	"context"
	"log"
	"net"
	"time"
)

const (
	roomAsk    = "privet-room?" // then 8 bytes of the asker's own
	roomAnswer = "privet-room!" // then the same 8 bytes and the room's link; no link = no DION here
)

// serveRoom answers at addr, the server's own address inside the VPN. The
// interface may come up after this process does, hence the retries.
func serveRoom(ctx context.Context, addr, link string) {
	log.Printf("DION room: set=%v, told to the clients at %s", link != "", addr)
	for said := false; ctx.Err() == nil; {
		if a, err := net.ResolveUDPAddr("udp4", addr); err != nil || a.IP.To4() == nil {
			log.Printf("DION room: %q is not an address, the apps will not learn it", addr)
			return
		} else if conn, err := net.ListenUDP("udp4", a); err == nil {
			stop := context.AfterFunc(ctx, func() { conn.Close() })
			answerRoom(conn, a.IP, link)
			stop()
			conn.Close()
		} else if !said {
			log.Printf("DION room: %v — trying on", err)
			said = true
		}
		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
		}
	}
}

func answerRoom(conn *net.UDPConn, own net.IP, link string) {
	inside := net.IPNet{IP: own.Mask(net.CIDRMask(24, 32)), Mask: net.CIDRMask(24, 32)}
	buf := make([]byte, 64)
	for {
		n, from, err := conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		// An address of the VPN's: the answer to it can only leave through the VPN.
		if n != len(roomAsk)+8 || !bytes.HasPrefix(buf, []byte(roomAsk)) || !inside.Contains(from.IP) {
			continue
		}
		_, _ = conn.WriteToUDP(append(append([]byte(roomAnswer), buf[len(roomAsk):n]...), link...), from)
	}
}
