package server

import (
	"context"
	"testing"
	"time"
)

// Of two members one goes silent while the other keeps talking: the downlink
// must leave the silent one, and return to it once it is heard steadily.
func TestDownlinkGoesAroundADeafConnection(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := &downlinkHub{ch: make(chan dlPacket)}
	deaf, live := &fakeConn{}, &fakeConn{}
	dst, lst := &connStat{id: 1}, &connStat{id: 2}
	go h.serveConn(ctx, deaf, dst)
	go h.serveConn(ctx, live, lst)
	for h.serving.Load() < 2 {
		time.Sleep(time.Millisecond)
	}
	// run sends the downlink for d; every packet is answered by the members in say.
	run := func(d time.Duration, say ...*connStat) {
		for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(time.Millisecond) {
			b := make([]byte, 100)
			h.ch <- dlPacket{buf: &b, n: len(b)}
			for _, st := range say {
				h.heardFrom(st, time.Now().UnixNano())
			}
		}
	}

	run(100*time.Millisecond, dst, lst)
	if deaf.count() == 0 || live.count() == 0 {
		t.Fatalf("both members talk, packets: %d and %d", deaf.count(), live.count())
	}
	run(stallAfter+100*time.Millisecond, lst) // time to notice
	before := deaf.count()
	run(300*time.Millisecond, lst)
	if got := deaf.count() - before; got > 1 { // 1: it may already stand in the queue
		t.Fatalf("a deaf connection was given %d packets", got)
	}
	run(stallBack/2, dst, lst)
	run(stallAfter+100*time.Millisecond, lst) // deaf again on its way back
	run(stallBack/2, dst, lst)
	if got := deaf.count() - before; got > 1 {
		t.Fatalf("not steady yet, but given %d packets", got)
	}
	run(stallBack/2+200*time.Millisecond, dst, lst)
	if got := deaf.count() - before; got < 5 {
		t.Fatalf("heard again, but given only %d packets", got)
	}
}

// Silence of the whole group is not deafness: whoever speaks next, everyone
// still serves the packets that wake the tunnel.
func TestQuietGroupIsNotDeaf(t *testing.T) {
	h := &downlinkHub{}
	h.serving.Store(30)
	st, other := &connStat{}, &connStat{}
	h.heardFrom(st, time.Now().Add(-time.Hour).UnixNano())
	for i := 0; i < 100; i++ {
		h.heardFrom(other, time.Now().UnixNano())
	}
	if h.stalled(st) {
		t.Fatal("100 packets from 30 members is an idle tunnel, not a deaf connection")
	}
}
