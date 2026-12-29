package proxy

import (
	"encoding/binary"
	"math"
	"sync"
	"time"
)

// The downlink put back in order before WireGuard gets it: the client's twin of
// server/core/server/reseq.go. The connections deliver one stream with different
// delays, WireGuard hands it on as it came, and the TCP senders inside the tunnel
// take the disorder for loss. Over LTE (2026-12-29) the path carried 50 Mbit/s
// with 0.1% lost, and TCP made 27 of it; in order it made 35, five pairs in turn,
// from a server that does not lose bursts (dlReadBuffer). By Wi-Fi nothing changes
// at 30 connections; at 45 it costs some 15%.
//
// Nothing is dropped, and nothing waits for what is lost: one connection keeps its
// order, so a counter that every connection has already gone past will not come.
// Without this rule each loss cost the whole hold, and with a server that loses
// bursts Wi-Fi went from 55 to 35 Mbit/s. A connection that went silent does not
// answer, so nothing waits longer than rxReseqHold either. What is given up and
// still comes passes out of turn. Small packets, the ACKs of an upload above all,
// need no order and pass at once: held, they cost the upload 13%.
const (
	rxReseqHold   = 100 * time.Millisecond
	rxReseqSmall  = 128                    // bytes with WireGuard's 32: a bare ACK, a ping
	rxReseqMax    = 2048                   // packets held, 4 MB: the iOS extension has 50 in all
	rxReseqWindow = 8192                   // a counter further ahead than this starts the order anew
	rxReseqQuiet  = 500 * time.Millisecond // a connection silent for so long is not asked
)

// rxItem is a packet on its way from the connection that brought it.
type rxItem struct {
	pkt  []byte
	conn int
}

type rxWaiting struct {
	ctr uint64
	at  time.Time
}

type rxReseq struct {
	mu        sync.Mutex // a closed bind's receiver may still be returning beside the new one
	started   bool
	idx, prev uint32 // the keypair kept in order, and the one before it, which passes as it comes
	next      uint64
	held      map[uint64][]byte // nil for a small one, already passed
	order     []rxWaiting       // held packets by arrival; entries below next are gone
	out       [][]byte          // ready for WireGuard
	last      map[int]rxWaiting // the highest counter each connection brought
}

func (r *rxReseq) push(pkt []byte, conn int, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(pkt) < rxWGTransportHdrLen || pkt[0] != rxWGMsgTypeTransport {
		r.out = append(r.out, pkt)
		return
	}
	idx, ctr := binary.LittleEndian.Uint32(pkt[4:]), binary.LittleEndian.Uint64(pkt[8:])
	if !r.started || (idx != r.idx && idx != r.prev) {
		r.releaseAll()
		r.started, r.prev, r.idx, r.next = true, r.idx, idx, ctr
		for c, l := range r.last {
			r.last[c] = rxWaiting{0, l.at}
		}
	}
	if r.last == nil {
		r.last = map[int]rxWaiting{}
	}
	if idx == r.idx {
		r.last[conn] = rxWaiting{max(ctr, r.last[conn].ctr), now}
	}
	if idx == r.idx && ctr >= r.next && ctr-r.next >= rxReseqWindow {
		r.releaseAll()
		r.next = ctr
	}
	if _, dup := r.held[ctr]; idx != r.idx || ctr < r.next || dup {
		r.out = append(r.out, pkt)
		return
	}
	if r.held == nil {
		r.held = map[uint64][]byte{}
	}
	if len(pkt) <= rxReseqSmall {
		r.out = append(r.out, pkt)
		pkt = nil
	}
	r.held[ctr] = pkt
	r.order = append(r.order, rxWaiting{ctr, now})
	upTo := r.next
	if ctr != r.next {
		upTo = r.passed(now)
	}
	r.release(upTo)
	if len(r.held) > rxReseqMax {
		r.release(r.order[0].ctr)
	}
}

// passed is the counter every connection has reached: what is missing below it is lost.
func (r *rxReseq) passed(now time.Time) uint64 {
	low := uint64(math.MaxUint64)
	for c, l := range r.last {
		if now.Sub(l.at) > rxReseqQuiet {
			delete(r.last, c)
		} else if l.ctr < low {
			low = l.ctr
		}
	}
	return low
}

// release hands on what is held up to ctr, holes or not, and what follows it without one.
func (r *rxReseq) release(ctr uint64) {
	for {
		pkt, ok := r.held[r.next]
		if !ok && r.next >= ctr {
			break
		}
		if ok {
			delete(r.held, r.next)
			if pkt != nil {
				r.out = append(r.out, pkt)
			}
		}
		r.next++
	}
	for len(r.order) > 0 && r.order[0].ctr < r.next {
		r.order = r.order[1:]
	}
}

func (r *rxReseq) releaseAll() {
	for len(r.order) > 0 {
		r.release(r.order[0].ctr)
	}
}

// expire gives up the holes that were waited for long enough and says how long
// the next one has left; 0 when nothing is held.
func (r *rxReseq) expire(now time.Time) time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	for len(r.order) > 0 {
		if left := rxReseqHold - now.Sub(r.order[0].at); left > 0 {
			return left
		}
		r.release(r.order[0].ctr)
	}
	return 0
}

func (r *rxReseq) ready() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.out) > 0
}

func (r *rxReseq) pop() []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.out) == 0 {
		return nil
	}
	pkt := r.out[0]
	r.out[0] = nil
	if r.out = r.out[1:]; len(r.out) == 0 {
		r.out = nil
	}
	return pkt
}
