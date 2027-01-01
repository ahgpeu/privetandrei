package server

import (
	"context"
	"sync"
	"testing"
	"time"
)

// A quiet tunnel's packets go over the quick relay alone; the others take over
// when it stands aside and when it does not keep up.
func TestQuickRelaysServeFirst(t *testing.T) {
	rate := downlinkPaceRate
	downlinkPaceRate = 247 * 1024
	ctx, cancel := context.WithCancel(context.Background())
	var writers sync.WaitGroup
	defer func() { cancel(); writers.Wait(); downlinkPaceRate = rate }()
	h := &downlinkHub{ch: make(chan dlPacket, dlQueueSize), quickCh: make(chan dlPacket, quickDepth)}
	conns, sts := []*fakeConn{{}, {}, {}}, make([]*connStat, 3)
	for i := range sts {
		sts[i] = &connStat{id: i, asideMember: asideMember{kick: make(chan struct{}, 1)}}
		h.claim(uint16(100+i), 1, sts[i], func() {})
	}
	sts[2].declarePace(1280)
	for i := range sts {
		writers.Go(func() { h.serveConn(ctx, conns[i], sts[i]) })
	}
	for h.serving.Load() < 3 || h.quickServing.Load() < 1 {
		time.Sleep(time.Millisecond)
	}
	give := func(n int, every time.Duration) (slow, quick int) {
		a, b := conns[0].count()+conns[1].count(), conns[2].count()
		for i := 0; i < n; i++ {
			buf := make([]byte, 1200)
			p := dlPacket{buf: &buf, n: len(buf)}
			if !h.enqueueQuick(p) {
				h.ch <- p
			}
			time.Sleep(every)
		}
		time.Sleep(50 * time.Millisecond)
		return conns[0].count() + conns[1].count() - a, conns[2].count() - b
	}
	if slow, quick := give(30, 2*time.Millisecond); slow != 0 || quick != 30 {
		t.Fatalf("a quiet tunnel: %d by the slow, %d by the quick", slow, quick)
	}
	if slow, _ := give(400, 0); slow == 0 {
		t.Fatal("the quick one is behind and nobody helped")
	}
	for len(h.quickCh)+len(h.ch) > 0 {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond) // what the writers have in hand
	h.noteAside(asideNoticeOf(1, 102))
	for h.quickServing.Load() > 0 {
		time.Sleep(time.Millisecond)
	}
	if slow, quick := give(20, 2*time.Millisecond); slow != 20 || quick != 0 {
		t.Fatalf("the quick one stands aside: %d by the slow, %d by the quick", slow, quick)
	}
	h.noteAside(asideNoticeOf(2))
	time.Sleep(2 * asidePoll)
	if _, quick := give(20, 2*time.Millisecond); quick != 20 {
		t.Fatalf("the quick one is back and got %d of 20", quick)
	}
	// Without a declaration nobody is quick.
	if (&connStat{}).quick() {
		t.Fatal("quick without a word of the client's")
	}
}
