package proxy

import "log"

// A tunnel that is sent into and says nothing back is asked at once. The zombie
// detector needs two minutes of silence and the watchdog as much, so a server
// that vanished without a goodbye, or a path that swallows packets with the
// network still up, left the user without internet for that long. Asking is the
// wake's own probe (wakeprobe.go): a healthy connection answers and nothing
// happens, one that says nothing for the probe's thirty seconds is dialled anew.
//
// No timer: the question is put by the packets themselves, so a tunnel at rest
// costs nothing. WireGuard retries an unanswered handshake every five seconds,
// so there is always a next packet to put it.
const (
	unansweredAfter = 10 // seconds
	unansweredAgain = 30 // between two questions
	// A WireGuard keepalive is a record of 32 bytes that nobody answers.
	wgKeepaliveLen = 32
)

func (p *Proxy) askIfUnanswered(n int, now int64) {
	if n <= wgKeepaliveLen {
		return
	}
	since := p.unansweredSince.Load()
	if since == 0 || p.lastRecvTime.Load() >= since {
		if since != now {
			p.unansweredSince.Store(now)
		}
		return
	}
	if now-since < unansweredAfter || !p.serverProbeable.Load() || p.activeConns.Load() == 0 {
		return
	}
	if p.unansweredSince.CompareAndSwap(since, now+unansweredAgain-unansweredAfter) {
		log.Printf("proxy: nothing heard for %d s behind what was sent — asking every connection", now-since)
		p.broadcastWake()
	}
}
