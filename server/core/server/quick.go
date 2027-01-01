package server

// The quick relays first. A phone may hold connections of two services at once:
// thirty over VK's relays, each policed to a few hundred KiB/s, and eight over
// DION's, which carry five times as much each. Given an equal turn, VK's took
// four packets of five even of a quiet tunnel, and a piece of a video was whole
// only when the slowest of thirty TCP legs had delivered its share: 360 KB came
// with pauses up to 0.02 s by DION alone, 0.6 s by VK alone and 1.7 s by both
// (lv02 to a phone by Wi-Fi, 2027-01-01).
//
// So while a quick connection serves, a packet goes to the quick ones' own short
// queue, and to everybody's only when that one is full: the two services still
// add up under load, and a quick relay that falls silent (stall.go, aside.go)
// leaves the whole stream to the others. Quick is a connection whose client
// declared more than the flag's pace (pacedecl.go); without one nothing changes.

// quickDepth is how far behind the quick ones may fall before the others help:
// 16 ms of eight DION connections' pace.
const quickDepth = 128

func (st *connStat) quick() bool {
	kib, ok := st.declaredPace()
	return ok && downlinkPaceRate > 0 && (kib == 0 || float64(kib)*1024 > downlinkPaceRate)
}

// enqueueQuick reports whether the quick ones took p.
func (h *downlinkHub) enqueueQuick(p dlPacket) bool {
	if h.quickServing.Load() == 0 {
		return false
	}
	select {
	case h.quickCh <- p:
		return true
	default:
		return false
	}
}

// setQuick counts a member in or out of the quick ones; in is the caller's own
// note of it. The last one out leaves what they had not taken to everybody.
func (h *downlinkHub) setQuick(in *bool, want bool) {
	if *in == want {
		return
	}
	*in = want
	if want {
		h.quickServing.Add(1)
		return
	}
	if h.quickServing.Add(-1) > 0 {
		return
	}
	for {
		select {
		case p := <-h.quickCh:
			select {
			case h.ch <- p:
			default:
				dlPool.Put(p.buf)
			}
		default:
			return
		}
	}
}
