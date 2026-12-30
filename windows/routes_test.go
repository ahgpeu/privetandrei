// SPDX-License-Identifier: MIT

package main

import (
	"net/netip"
	"testing"
)

func TestBestRoute(t *testing.T) {
	r := func(luid uint64, dst, via string, metric uint32) route {
		return route{luid, netip.MustParsePrefix(dst), netip.MustParseAddr(via), metric}
	}
	const wifi, lan, tunnel = 1, 2, 9
	table := []route{
		r(wifi, "0.0.0.0/0", "192.168.1.1", 50),
		r(lan, "0.0.0.0/0", "10.0.0.1", 25),
		r(lan, "10.0.0.0/24", "0.0.0.0", 281),
		r(tunnel, "0.0.0.0/1", "0.0.0.0", 0),
		r(tunnel, "128.0.0.0/1", "0.0.0.0", 0),
	}
	for _, c := range []struct {
		to   string
		luid uint64
		via  string
		pin  bool
	}{
		{"87.240.1.1", lan, "10.0.0.1", true},  // the cheaper default, never the tunnel's half
		{"203.0.113.9", lan, "10.0.0.1", true}, // the upper half too
		{"10.0.0.7", lan, "0.0.0.0", false},    // the home network wins by itself
	} {
		got, ok := bestRoute(table, netip.MustParseAddr(c.to), tunnel)
		if !ok || got.luid != c.luid || got.via.String() != c.via || needsPin(got) != c.pin {
			t.Errorf("%s: %+v ok=%v pin=%v", c.to, got, ok, needsPin(got))
		}
	}
	if _, ok := bestRoute(table[3:], netip.MustParseAddr("87.240.1.1"), tunnel); ok {
		t.Error("no network: the tunnel's own route was taken for one")
	}
}
