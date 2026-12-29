package proxy

import (
	"context"
	"encoding/binary"
	"math/rand"
	"slices"
	"testing"
	"time"
)

// big is a packet that waits for its turn.
func big(idx uint32, ctr uint64) []byte {
	return append(wgTransportPkt(idx, ctr), make([]byte, rxReseqSmall)...)
}

func drained(r *rxReseq) (c []uint64) {
	for p := r.pop(); p != nil; p = r.pop() {
		c = append(c, binary.LittleEndian.Uint64(p[8:]))
	}
	return
}

func wantOrder(t *testing.T, what string, got, want []uint64) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("%s: %v, want %v", what, got, want)
	}
}

// Connection 1 is the slow one: what it has not brought yet may still come.
func TestDownlinkIsPutBackInOrder(t *testing.T) {
	r, now := &rxReseq{}, time.Now()
	r.push(big(7, 0), 1, now)
	for _, c := range []uint64{2, 3} {
		r.push(big(7, c), 0, now)
	}
	wantOrder(t, "a hole", drained(r), []uint64{0})
	r.push(big(7, 1), 1, now)
	wantOrder(t, "a filled hole", drained(r), []uint64{1, 2, 3})

	// 4 waits for the hold and no longer; then it passes when it comes.
	r.push(big(7, 5), 0, now)
	r.push(big(7, 6), 0, now.Add(rxReseqHold/2))
	if left := r.expire(now.Add(rxReseqHold / 2)); left != rxReseqHold/2 || r.ready() {
		t.Fatalf("left %s, ready %v before the hold ended", left, r.ready())
	}
	if left := r.expire(now.Add(rxReseqHold)); left != 0 {
		t.Fatalf("still waiting %s after the hold", left)
	}
	r.push(big(7, 4), 1, now)
	wantOrder(t, "a late packet", drained(r), []uint64{5, 6, 4})

	// 7 is lost: both connections went past it, nobody waits.
	r.push(big(7, 8), 0, now)
	wantOrder(t, "one went past", drained(r), nil)
	r.push(big(7, 9), 1, now)
	wantOrder(t, "all went past", drained(r), []uint64{8, 9})

	// A rekey: what the old keypair holds goes first, its stragglers pass, the new one is ordered.
	r.push(big(7, 12), 0, now)
	for _, c := range []uint64{0, 2} {
		r.push(big(8, c), 0, now)
	}
	r.push(big(7, 11), 1, now)
	r.push(big(8, 1), 1, now)
	wantOrder(t, "a rekey", drained(r), []uint64{12, 0, 11, 1, 2})

	// A leap and a duplicate hold nothing up.
	r.push(big(8, 4), 0, now)
	r.push(big(8, 4), 0, now)
	r.push(big(8, 1<<63), 0, now)
	wantOrder(t, "a leap", drained(r), []uint64{4, 4, 1 << 63})
	if len(r.held)+len(r.order) != 0 {
		t.Fatalf("%d held, %d in order", len(r.held), len(r.order))
	}

	// A small one passes at once and leaves no hole behind it.
	r.push(big(8, 1<<63+3), 0, now)
	r.push(wgTransportPkt(8, 1<<63+2), 0, now)
	wantOrder(t, "a small one", drained(r), []uint64{1<<63 + 2})
	r.push(big(8, 1<<63+1), 1, now)
	wantOrder(t, "after a small one", drained(r), []uint64{1<<63 + 1, 1<<63 + 3})

	// A connection silent for long is not asked.
	now = now.Add(rxReseqQuiet + time.Millisecond)
	r.push(big(8, 1<<63+5), 0, now)
	wantOrder(t, "a silent connection", drained(r), []uint64{1<<63 + 5})
}

func TestDownlinkHoldIsBoundedAndLosesNothing(t *testing.T) {
	r, now := &rxReseq{}, time.Now()
	r.push(big(1, 0), 1, now)
	for c := uint64(2); c < 3*rxReseqMax; c++ { // 1 never comes
		r.push(big(1, c), 0, now)
		if len(r.held) > rxReseqMax {
			t.Fatalf("%d held", len(r.held))
		}
	}
	r.expire(now.Add(rxReseqHold))
	if got := drained(r); len(got) != 3*rxReseqMax-1 || !slices.IsSorted(got) {
		t.Fatalf("%d came out, sorted %v", len(got), slices.IsSorted(got))
	}

	// Through the real receive path: eight connections, each in order, mixed at random, some lost.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const n, conns = 4000, 8
	p := &Proxy{ctx: ctx, recvCh: make(chan rxItem, n)}
	var line [conns][]uint64
	want := 0
	for c := uint64(0); c < n; c++ {
		if c < conns || c%97 != 0 {
			line[c%conns] = append(line[c%conns], c)
			want++
		}
	}
	for i := range line { // all are known from the start
		p.enqueueRecv(ctx, i, big(3, line[i][0]))
		line[i] = line[i][1:]
	}
	for left := want - conns; left > 0; {
		if i := rand.Intn(conns); len(line[i]) > 0 {
			p.enqueueRecv(ctx, i, big(3, line[i][0]))
			line[i] = line[i][1:]
			left--
		}
	}
	buf, last := make([]byte, 2048), int64(-1)
	for i := 0; i < want; i++ {
		if _, err := p.ReceivePacket(buf); err != nil {
			t.Fatal(err)
		}
		c := int64(binary.LittleEndian.Uint64(buf[8:]))
		if c <= last {
			t.Fatalf("%d after %d", c, last)
		}
		last = c
	}
}
