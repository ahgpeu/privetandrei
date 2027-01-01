package proxy

import (
	"encoding/binary"
	"log"
	"sync"
	"sync/atomic"
	"time"
)

// A connection whose relay went silent goes on taking its share of the packets:
// nothing refuses them, the 64 KiB of its socket (sndbuf.go) are hundreds of
// packets on a quiet tunnel, and the zombie detector needs two minutes. With
// VK's thirty dead beside eight live ones of DION, 65-100% of the packets were
// lost for as long as it was watched, two and a half minutes (a stand, 2026-12-31).
//
// So a packet sent on a connection that has said nothing for a moment is
// followed by a ping, which the server echoes on the same connection. No answer
// for asideAfter, while others are heard, and the connection stands aside: it
// takes no packets, the server is told to give it none (asideNotice), and it is
// asked again and again until it answers steadily or is replaced. An idle tunnel
// sends nothing more than before.
//
// DION's eight are asked at any packet of the tunnel, not only at their own: the
// server gives them the downlink first, so half of them dead is half of a video
// lost, and their own turn comes once in thirty-eight (4 of 8 dead on a stand:
// 117 packets lost before they stood aside, 41 now).
const (
	asideQuiet   = 300 * time.Millisecond // heard this recently, a connection is not asked
	asideAfter   = 600 * time.Millisecond // an answer takes 0.1-0.3 s under load
	asideBack    = 2                      // answered pings in a row before it is used again
	asideGiveUp  = 50                     // pings unanswered, half a minute of them: replaced
	asideTellers = 3                      // connections that carry a notice: they cross UDP
)

// asideNotice: 0xff 'A' 'S' 'D', a counter (a later notice may overtake an
// earlier one), and a bit for every connection index the server is to leave
// alone. It is repeated every second while there are any; the server forgets it
// by itself (server/core/server/aside.go). An old server hands it to WireGuard,
// which drops it.
const (
	asideConns     = 160 // 120 of VK, 32 of DION behind them
	asideNoticeLen = 8 + asideConns/8
)

var asideMagic = []byte{0xff, 'A', 'S', 'D'}

type asideConn struct {
	idx     int
	quick   bool         // DION's
	askedAt atomic.Int64 // the first ping not answered since, ns; 0 = none
	heardAt atomic.Int64
	out     atomic.Bool
	ask     chan struct{} // to its ping goroutine: ping now
	tell    chan struct{} // to its ping goroutine: carry a notice
	kick    chan struct{} // to its writer, which may be parked in the shared queue

	missed, good int // under the board's lock
}

type asideBoard struct {
	probeable  atomic.Bool // the server echoes pings; without that silence says nothing
	heardAt    atomic.Int64
	aliveSince atomic.Int64 // when the tunnel was heard again after a silence: a sleep is nobody's fault
	nOut       atomic.Int32
	n          atomic.Int32
	sweptAt    atomic.Int64 // when DION's were last looked at

	mu     sync.Mutex
	conns  map[int]*asideConn
	seq    uint32
	toldAt time.Time
}

func newAsideBoard() *asideBoard {
	return &asideBoard{conns: map[int]*asideConn{}, seq: uint32(time.Now().Unix())}
}

func poke(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

func (b *asideBoard) join(idx int, quick bool) *asideConn {
	c := &asideConn{idx: idx, quick: quick, ask: make(chan struct{}, 1), tell: make(chan struct{}, 1), kick: make(chan struct{}, 1)}
	c.heardAt.Store(time.Now().UnixNano())
	b.mu.Lock()
	defer b.mu.Unlock()
	if old := b.conns[idx]; old != nil && old.out.Swap(false) {
		b.nOut.Add(-1)
	}
	b.conns[idx] = c
	b.n.Store(int32(len(b.conns)))
	return c
}

func (b *asideBoard) leave(c *asideConn) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.conns[c.idx] != c {
		return
	}
	delete(b.conns, c.idx)
	b.n.Store(int32(len(b.conns)))
	if c.out.Swap(false) {
		b.nOut.Add(-1)
		b.tellLocked(time.Now())
	}
}

// aside: c is to take no packets. Never all of them: then nobody is better.
func (b *asideBoard) aside(c *asideConn) bool {
	return c.out.Load() && b.nOut.Load() < b.n.Load()
}

// sent: a packet has gone out on c.
func (b *asideBoard) sent(c *asideConn, now time.Time) {
	if c.askedAt.Load() == 0 && now.UnixNano()-c.heardAt.Load() > int64(asideQuiet) {
		b.askOf(c, now)
	}
	if last := b.sweptAt.Load(); now.UnixNano()-last < int64(asideQuiet/3) || !b.sweptAt.CompareAndSwap(last, now.UnixNano()) {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, o := range b.conns {
		if o.quick && now.UnixNano()-o.heardAt.Load() > int64(asideQuiet) {
			b.askOf(o, now)
		}
	}
}

func (b *asideBoard) askOf(c *asideConn, now time.Time) {
	if b.probeable.Load() && c.askedAt.CompareAndSwap(0, now.UnixNano()) {
		poke(c.ask)
	}
}

// heard: anything of the server's has come on c.
func (b *asideBoard) heard(c *asideConn, now time.Time) {
	c.heardAt.Store(now.UnixNano())
	if before := b.heardAt.Swap(now.UnixNano()); now.UnixNano()-before > int64(3*asideAfter) {
		b.aliveSince.Store(now.UnixNano())
	}
	if c.askedAt.Load() != 0 {
		c.askedAt.Store(0)
	}
}

// owes: c is to be pinged again.
func (b *asideBoard) owes(c *asideConn) bool { return c.out.Load() || c.askedAt.Load() != 0 }

// pinging is called before every ping of c, whoever wants it, and judges them
// all: a connection stuck in its own write cannot do it for itself. True when c
// has not answered for too long.
func (b *asideBoard) pinging(c *asideConn, now time.Time) (dead bool) {
	if !b.probeable.Load() {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.conns[c.idx] != c {
		return false
	}
	if c.askedAt.CompareAndSwap(0, now.UnixNano()) {
		c.missed = 0
		c.good++
	} else {
		c.good = 0
		if now.UnixNano()-b.heardAt.Load() < int64(2*asideAfter) { // nobody is heard: that is the network
			c.missed++
		}
	}
	changed := false
	if c.out.Load() && c.good >= asideBack {
		c.out.Store(false)
		b.nOut.Add(-1)
		changed = true
		poke(c.kick)
		log.Printf("proxy: [conn %d] answers again: back in use", c.idx)
	}
	heard, alive := b.heardAt.Load(), b.aliveSince.Load()
	for _, o := range b.conns {
		asked := o.askedAt.Load()
		if o.out.Load() || asked == 0 || now.UnixNano()-max(asked, alive) < int64(asideAfter) || heard <= asked {
			continue
		}
		o.good = 0
		o.out.Store(true)
		b.nOut.Add(1)
		changed = true
		log.Printf("proxy: [conn %d] no answer for %s while others are heard: it stands aside", o.idx, time.Duration(now.UnixNano()-asked).Round(10*time.Millisecond))
		poke(o.kick)
		poke(o.ask)
	}
	if changed && b.nOut.Load() > 0 { // where one died there may be more
		for _, o := range b.conns {
			if !o.out.Load() && now.UnixNano()-o.heardAt.Load() > int64(asideQuiet) {
				b.askOf(o, now)
			}
		}
	}
	if changed || b.nOut.Load() > 0 && now.Sub(b.toldAt) >= time.Second {
		b.tellLocked(now)
	}
	return c.out.Load() && c.missed >= asideGiveUp
}

// tellLocked has the connections heard last carry the notice.
func (b *asideBoard) tellLocked(now time.Time) {
	b.toldAt = now
	b.seq++
	var best [asideTellers]*asideConn
	for _, o := range b.conns {
		if o.out.Load() {
			continue
		}
		for i := range best {
			if best[i] == nil || o.heardAt.Load() > best[i].heardAt.Load() {
				best[i], o = o, best[i]
			}
			if o == nil {
				break
			}
		}
	}
	for _, o := range best {
		if o != nil {
			poke(o.tell)
		}
	}
}

func (b *asideBoard) notice() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := make([]byte, asideNoticeLen)
	copy(n, asideMagic)
	binary.BigEndian.PutUint32(n[4:], b.seq)
	if b.nOut.Load() < b.n.Load() {
		for i, o := range b.conns {
			if i >= 0 && i < asideConns && o.out.Load() {
				n[8+i/8] |= 1 << (i % 8)
			}
		}
	}
	return n
}
