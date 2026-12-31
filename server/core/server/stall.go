package server

import (
	"context"
	"log"
	"sync/atomic"
	"time"
)

// A relay connection sometimes goes deaf both ways for up to 13 s, its TCP
// backing off between retries, while the others carry on. The server cannot see
// that (its own leg to the relay is UDP), so the hub went on handing the
// connection its share of the packets, and the apps' TCP read them as loss:
// download fell from 84 to 12-14 Mbit/s with two such connections of 45
// (measured 2026-12-29).
//
// The client spreads its packets over all its connections, so one that stays
// silent through many turns of the others is deaf. Its writer takes nothing
// from the queue until it has been heard steadily again: on its way back a
// connection lets a few packets through and goes deaf anew, seven times in half
// a minute in one measured case, losing what it was given each time.
const (
	stallTurns = 10                     // packets per member the group sent meanwhile; an idle tunnel never gets there
	stallAfter = 300 * time.Millisecond // ...and at least this long
	stallBack  = 3 * time.Second        // of steady hearing before it is used again; costs 1/45 of the speed
	stallPoll  = 20 * time.Millisecond
)

// hearing is what a connection last said, in its group's count of packets.
type hearing struct {
	heardPkt atomic.Int64
	heardNs  atomic.Int64
}

func (h *downlinkHub) heardFrom(st *connStat, nowNs int64) {
	st.heardPkt.Store(h.upPkts.Add(1))
	st.heardNs.Store(nowNs)
}

func (h *downlinkHub) stalled(st *connStat) bool {
	return h.upPkts.Load()-st.heardPkt.Load() >= stallTurns*h.serving.Load() &&
		time.Now().UnixNano()-st.heardNs.Load() >= int64(stallAfter)
}

// waitHeard blocks from a stall of st to its steady return; false when ctx ended first.
func (h *downlinkHub) waitHeard(ctx context.Context, st *connStat) bool {
	if !h.stalled(st) {
		return true
	}
	silentSince := time.Unix(0, st.heardNs.Load())
	tick := time.NewTicker(stallPoll)
	defer tick.Stop()
	for steady := time.Now(); time.Since(steady) < stallBack; {
		select {
		case <-ctx.Done():
			return false
		case <-tick.C:
		}
		if h.stalled(st) {
			steady = time.Now()
		}
	}
	log.Printf("conn %d went deaf: the downlink went around it for %s", st.id, time.Since(silentSince).Round(10*time.Millisecond))
	return true
}
