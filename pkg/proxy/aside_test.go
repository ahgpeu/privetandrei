package proxy

import (
	"testing"
	"time"
)

// step plays a second of the ping goroutines: whoever owes an answer or was
// asked is pinged, and the ones in alive answer.
func asideStep(b *asideBoard, all []*asideConn, now time.Time, alive func(*asideConn) bool) {
	for _, c := range all {
		select {
		case <-c.ask:
			b.pinging(c, now)
		default:
			if b.owes(c) {
				b.pinging(c, now)
			}
		}
	}
	for _, c := range all {
		if alive(c) && c.askedAt.Load() != 0 {
			b.heard(c, now.Add(100*time.Millisecond))
		}
	}
}

func TestSilentConnectionsStandAside(t *testing.T) {
	b := newAsideBoard()
	b.probeable.Store(true)
	var all []*asideConn
	for i := 0; i < 38; i++ {
		all = append(all, b.join(i, i >= 30))
	}
	now := time.Now().Add(time.Minute)
	out := func() (n int) {
		for _, c := range all {
			if b.aside(c) {
				n++
			}
		}
		return n
	}
	everyone := func(*asideConn) bool { return true }
	dion := func(c *asideConn) bool { return c.idx >= 30 }
	run := func(sec int, alive func(*asideConn) bool) {
		for i := 0; i < sec; i++ {
			for _, c := range []*asideConn{all[i%38], all[(i+31)%38]} { // a quiet tunnel
				if !b.aside(c) {
					b.sent(c, now)
				}
			}
			asideStep(b, all, now, alive)
			now = now.Add(time.Second)
		}
	}

	if run(20, everyone); out() != 0 {
		t.Fatalf("all answer, %d stand aside", out())
	}
	if run(4, dion); out() != 30 {
		t.Fatalf("VK's 30 are silent for 4 s, %d stand aside", out())
	}
	n := b.notice()
	if n[8] != 0xff || n[8+3] != 0x3f || n[8+4] != 0 {
		t.Fatalf("the notice names %x", n[8:])
	}
	if run(4, everyone); out() != 0 {
		t.Fatalf("all answer again, %d still stand aside", out())
	}
	if n := b.notice(); n[8] != 0 {
		t.Fatal("the notice still names connections that answer")
	}
	if run(10, func(*asideConn) bool { return false }); out() != 0 {
		t.Fatalf("nobody answers: that is the network, yet %d stand aside", out())
	}

	// A sleep: pinged before it, answered after it, some a moment later than others.
	run(5, everyone)
	for _, c := range all {
		b.askOf(c, now)
	}
	now = now.Add(10 * time.Minute)
	b.heard(all[0], now)
	asideStep(b, all, now.Add(200*time.Millisecond), everyone)
	if out() != 0 {
		t.Fatalf("a sleep put %d aside", out())
	}

	// Silent for good: replaced; and what stood aside leaves nothing behind.
	run(3, everyone)
	dead := false
	for i := 0; i < asideGiveUp+5 && !dead; i++ {
		b.askOf(all[0], now)
		dead = b.pinging(all[0], now)
		for _, c := range all[1:] {
			b.heard(c, now.Add(time.Millisecond))
		}
		now = now.Add(time.Second)
	}
	if !dead {
		t.Fatal("a connection that never answers was not given up")
	}
	if b.leave(all[0]); b.nOut.Load() != 0 || b.notice()[8] != 0 {
		t.Fatal("a connection that left still stands aside")
	}
}

// Without an echo from the server silence says nothing.
func TestNobodyStandsAsideWithoutEchoes(t *testing.T) {
	b := newAsideBoard()
	a, c := b.join(0, false), b.join(1, false)
	now := time.Now().Add(time.Minute)
	for i := 0; i < 5; i++ {
		b.sent(a, now)
		b.pinging(a, now)
		b.heard(c, now)
		now = now.Add(time.Second)
	}
	if b.aside(a) {
		t.Fatal("stands aside though the server never echoed a ping")
	}
}

// A dead connection of DION's is found by the others' traffic, before its own turn.
func TestDIONIsAskedAtAnyPacket(t *testing.T) {
	b := newAsideBoard()
	b.probeable.Store(true)
	vk, dead, live := b.join(0, false), b.join(30, true), b.join(31, true)
	now := time.Now().Add(time.Minute)
	for end := now.Add(1200 * time.Millisecond); now.Before(end); now = now.Add(20 * time.Millisecond) {
		b.heard(vk, now)
		b.heard(live, now)
		b.sent(vk, now)
		select {
		case <-dead.ask:
			b.pinging(dead, now)
		default:
		}
		b.pinging(live, now)
		b.heard(live, now)
	}
	if !b.aside(dead) || b.aside(live) || b.aside(vk) {
		t.Fatalf("aside: the dead %v, the live %v, VK's %v", b.aside(dead), b.aside(live), b.aside(vk))
	}
}
