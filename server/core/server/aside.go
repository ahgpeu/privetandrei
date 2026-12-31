package server

import (
	"context"
	"encoding/binary"
	"sync/atomic"
	"time"
)

// The client's word on which of its connections do not answer: 0xff 'A' 'S'
// 'D', a counter, and a bit for every connection index (pkg/proxy/aside.go).
// They get nothing from the group's queue until a later notice says otherwise.
// Only the client can tell: it pings a connection and hears the echo on it or
// not, while here a silent connection of a quiet tunnel looks like a healthy
// one (stall.go needs a busy tunnel). The client repeats the notice every
// second; asideFor without one and it is void.
const (
	asideNoticeLen = 8 + 20
	asideFor       = 4 * time.Second
	asidePoll      = 50 * time.Millisecond
)

var asideMagic = []byte{0xff, 'A', 'S', 'D'}

type asideNotice struct {
	seq   uint32
	bits  [asideNoticeLen - 8]byte
	until time.Time
}

// asideMember is a connection's part of it.
type asideMember struct {
	idx  atomic.Int32  // the client's index + 1 (claim); 0 = not named yet
	kick chan struct{} // its writer may be parked in the shared queue, first in line
}

func isAsideNotice(buf []byte) bool {
	return len(buf) == asideNoticeLen && string(buf[:4]) == string(asideMagic)
}

func (n *asideNotice) names(st *connStat) bool {
	i := int(st.asideMember.idx.Load()) - 1
	return n != nil && i >= 0 && i < len(n.bits)*8 && n.bits[i/8]&(1<<(i%8)) != 0 && time.Now().Before(n.until)
}

// noteAside takes a notice, unless a later one is in force or it leaves nobody
// to serve the queue.
func (h *downlinkHub) noteAside(buf []byte) {
	n := &asideNotice{seq: binary.BigEndian.Uint32(buf[4:]), until: time.Now().Add(asideFor)}
	copy(n.bits[:], buf[8:])
	h.membersMu.Lock()
	defer h.membersMu.Unlock()
	if old := h.asideNow.Load(); old != nil && int32(n.seq-old.seq) < 0 {
		return
	}
	left := 0
	for _, m := range h.members {
		if !n.names(m.st) {
			left++
		}
	}
	if left == 0 {
		return
	}
	h.asideNow.Store(n)
	for _, m := range h.members {
		if n.names(m.st) {
			select {
			case m.st.kick <- struct{}{}:
			default:
			}
		}
	}
}

// waitAside blocks while the client says st does not answer; false when ctx ended first.
func (h *downlinkHub) waitAside(ctx context.Context, st *connStat) bool {
	for h.asideNow.Load().names(st) {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(asidePoll):
		}
	}
	return true
}
