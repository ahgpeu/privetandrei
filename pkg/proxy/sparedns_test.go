// SPDX-License-Identifier: MIT

package proxy

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
)

func TestNamesFromAPublicServer(t *testing.T) {
	sys, pub := systemDNS, publicDNS
	t.Cleanup(func() { systemDNS, publicDNS = sys, pub; spareFound = map[string]spareEntry{} })
	good := netip.MustParseAddr("192.0.2.7")
	asked := 0
	publicDNS = func(_ context.Context, server, _ string) ([]netip.Addr, error) {
		asked++
		if server == spareServers[0] {
			return nil, errors.New("silent")
		}
		return []netip.Addr{good}, nil
	}
	for name, c := range map[string]struct {
		answer []netip.Addr
		err    error
		spare  bool
	}{
		"known.test":    {answer: []netip.Addr{netip.MustParseAddr("198.51.100.1")}},
		"six.test":      {answer: []netip.Addr{netip.MustParseAddr("2001:db8::1")}},
		"unknown.test":  {err: errors.New("no such host"), spare: true},
		"zero.test":     {answer: []netip.Addr{netip.MustParseAddr("0.0.0.0")}, spare: true},
		"loopback.test": {answer: []netip.Addr{netip.MustParseAddr("127.0.0.1")}, spare: true},
		"router.test":   {answer: []netip.Addr{netip.MustParseAddr("192.168.1.1")}, spare: true},
	} {
		systemDNS = func(context.Context, string, string) ([]netip.Addr, error) { return c.answer, c.err }
		asked = 0
		if got := spareFor(context.Background(), name); (len(got) == 1 && got[0] == good) != c.spare || (asked > 0) != c.spare {
			t.Errorf("%s: %v, public servers asked %d times", name, got, asked)
		}
		asked = 0
		spareFor(context.Background(), name)
		if asked != 0 {
			t.Errorf("%s: asked again at once", name)
		}
	}

	// The dial goes to the address found.
	var hooked []string
	SetDialHook(func(_, address string) error { hooked = append(hooked, address); return errDeadAddress })
	t.Cleanup(func() { SetDialHook(nil) })
	if _, err := namedOrSpare(vkDiagDialer())(context.Background(), "tcp", net.JoinHostPort("unknown.test", "443")); err == nil {
		t.Fatal("connected to a dead address")
	}
	if len(hooked) == 0 || hooked[0] != "192.0.2.7:443" {
		t.Errorf("dialled %v", hooked)
	}
}
