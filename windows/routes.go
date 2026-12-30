// SPDX-License-Identifier: MIT

package main

// Which way a packet leaves without us: the choice Windows itself makes, minus our own adapter.

import "net/netip"

type route struct {
	luid   uint64 // the interface
	dst    netip.Prefix
	via    netip.Addr // unspecified: on the link itself
	metric uint32     // the route's and the interface's together
}

// bestRoute is the longest prefix, then the lowest metric, that is not on the adapter skip.
func bestRoute(table []route, to netip.Addr, skip uint64) (best route, ok bool) {
	for _, r := range table {
		if r.luid == skip || !r.dst.Contains(to) {
			continue
		}
		if !ok || r.dst.Bits() > best.dst.Bits() || r.dst.Bits() == best.dst.Bits() && r.metric < best.metric {
			best, ok = r, true
		}
	}
	return best, ok
}

// needsPin: the tunnel takes 0.0.0.0/1 and 128.0.0.0/1, so only a longer prefix (the home
// network, another host route) still wins without help.
func needsPin(r route) bool { return r.dst.Bits() <= 1 }
