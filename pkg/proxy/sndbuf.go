package proxy

import (
	"log"
	"net"
)

// relaySendBuffer bounds what the kernel queues on one relay connection.
//
// Without it a connection the relay stopped acknowledging kept taking its 1/30
// of the packets into a send buffer that grew to 3.8 MB: they arrived seconds
// late, the apps' TCP read that as loss, and upload fell from 60 to 16-35 Mbit/s
// until the connection woke (measured 2026-12-29, Android). Once the buffer is
// full the writer blocks and the other connections take the packets.
//
// 64 KiB is 250 ms at the ~253 KiB/s VK allows one connection; a healthy one
// held 7 KiB at most. Linux doubles the value for its own bookkeeping.
const relaySendBuffer = 64 << 10

func boundSendBuffer(c net.Conn) {
	if tc, ok := c.(*net.TCPConn); ok {
		if err := tc.SetWriteBuffer(relaySendBuffer); err != nil {
			log.Printf("proxy: relay send buffer left at the system default: %v", err)
		}
	}
}
