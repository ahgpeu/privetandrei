package server

import (
	"context"
	"encoding/binary"
	"testing"
	"time"
)

func asideNoticeOf(seq uint32, idx ...int) []byte {
	b := make([]byte, asideNoticeLen)
	copy(b, asideMagic)
	binary.BigEndian.PutUint32(b[4:], seq)
	for _, i := range idx {
		b[8+i/8] |= 1 << (i % 8)
	}
	return b
}

func TestDownlinkLeavesOutWhomTheClientNames(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := &downlinkHub{ch: make(chan dlPacket)}
	conns, sts := []*fakeConn{{}, {}}, make([]*connStat, 2)
	for i := range sts {
		sts[i] = &connStat{id: i, asideMember: asideMember{kick: make(chan struct{}, 1)}}
		h.claim(uint16(100+i), 1, sts[i], func() {})
		go h.serveConn(ctx, conns[i], sts[i])
	}
	for h.serving.Load() < 2 {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond) // both writers stand in the queue
	give := func(n int) (int, int) {
		a, b := conns[0].count(), conns[1].count()
		for i := 0; i < n; i++ {
			p := make([]byte, 100)
			h.ch <- dlPacket{buf: &p, n: len(p)}
			time.Sleep(time.Millisecond)
		}
		return conns[0].count() - a, conns[1].count() - b
	}
	if !isAsideNotice(asideNoticeOf(5, 100)) || isAsideNotice(asideNoticeOf(5, 100)[1:]) {
		t.Fatal("the notice is not recognised by its form")
	}

	h.noteAside(asideNoticeOf(5, 100))
	time.Sleep(20 * time.Millisecond)
	if a, b := give(20); a != 0 || b != 20 {
		t.Fatalf("connection 100 is named, packets: %d and %d", a, b)
	}
	h.noteAside(asideNoticeOf(4)) // late
	time.Sleep(2 * asidePoll)
	if a, _ := give(10); a != 0 {
		t.Fatal("an earlier notice overruled a later one")
	}
	h.noteAside(asideNoticeOf(6, 100, 101)) // would leave nobody
	if a, b := give(10); a != 0 || b != 10 {
		t.Fatalf("everybody is named, packets: %d and %d", a, b)
	}
	h.noteAside(asideNoticeOf(7))
	time.Sleep(2 * asidePoll)
	if a, _ := give(10); a == 0 {
		t.Fatal("named no more, but given nothing")
	}
	h.noteAside(asideNoticeOf(8, 100))
	old := *h.asideNow.Load()
	old.until = time.Now()
	h.asideNow.Store(&old)
	time.Sleep(2 * asidePoll)
	if a, _ := give(10); a == 0 {
		t.Fatal("a notice nobody repeats must run out")
	}
}
