// SPDX-License-Identifier: MIT

package outside

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.zx2c4.com/wireguard/tun/netstack"
	"gvisor.dev/gvisor/pkg/tcpip/header"
)

func TestNames(t *testing.T) {
	got, err := Names("https://www.Gosuslugi.ru/help?a=b\n*.sberbank.ru, ru;  госуслуги.рф\ngosuslugi.ru.\n")
	if err != nil || strings.Join(got, " ") != "gosuslugi.ru sberbank.ru ru госуслуги.рф" {
		t.Errorf("%q %v", got, err)
	}
	for _, bad := range []string{"10.0.0.1", "a b..c", "http://", "a_b?c.ru", strings.Repeat("a", 64) + ".ru"} {
		if got, err := Names(bad); err == nil {
			t.Errorf("%q is taken as %q", bad, got)
		}
	}
	if got, err := Names(" \n"); err != nil || len(got) != 0 {
		t.Errorf("an empty list: %q %v", got, err)
	}
	if New(nil, nil) != nil {
		t.Error("an empty list changes the tunnel")
	}
}

// own is an address of this machine that is not the loopback: a packet to that one never leaves a stack.
func own(t *testing.T) netip.Addr {
	all, _ := net.InterfaceAddrs()
	for _, a := range all {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() {
			return netip.AddrFrom4([4]byte(n.IP.To4()))
		}
	}
	t.Skip("no network here")
	return netip.Addr{}
}

// The phone's apps are a stack; what comes out of the wrapped device is what the tunnel would carry.
func TestSitesGoPastTheTunnel(t *testing.T) {
	here := own(t)
	site, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("0123456789", 200_000)
	go http.Serve(site, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			n, _ := io.Copy(io.Discard, r.Body)
			io.WriteString(w, strings.Repeat("x", int(n/100_000)))
			return
		}
		io.WriteString(w, big)
	}))
	defer site.Close()
	_, port, _ := net.SplitHostPort(site.Addr().String())

	device, apps, err := netstack.CreateNetTUN([]netip.Addr{netip.MustParseAddr("10.66.66.2")}, []netip.Addr{DNS}, 1280)
	if err != nil {
		t.Fatal(err)
	}
	var looked atomic.Int32
	s := New([]string{"site.test", "dead.test"}, func(_ context.Context, name string) ([]netip.Addr, error) {
		looked.Add(1)
		if strings.HasSuffix(name, "dead.test") {
			return nil, errors.New("no such host")
		}
		return []netip.Addr{here}, nil
	})
	if got := s.Servers([]string{"fd00::1", "10.66.66.1"}); len(got) != 1 || got[0] != DNS.String() {
		t.Fatalf("the system is told to ask %v", got)
	}
	d, err := s.Wrap(device)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	// The tunnel's far end: a DNS server at 10.66.66.1 that gives everyone 203.0.113.9, and nothing else.
	var carried, dnsAsked, toSite atomic.Int32
	go func() {
		bufs, sizes := [][]byte{make([]byte, 2048)}, []int{0}
		for {
			if _, err := d.Read(bufs, sizes, 16); errors.Is(err, os.ErrClosed) {
				return
			}
			if sizes[0] == 0 {
				continue
			}
			carried.Add(1)
			ip := header.IPv4(bufs[0][16 : 16+sizes[0]])
			if !ip.IsChecksumValid() {
				t.Error("a packet with a wrong IP checksum")
			}
			if ip.DestinationAddress().String() == here.String() {
				toSite.Add(1)
			}
			if ip.DestinationAddress().String() != "10.66.66.1" || ip.TransportProtocol() != header.UDPProtocolNumber {
				continue
			}
			u := header.UDP(ip.Payload())
			if !u.IsChecksumValid(ip.SourceAddress(), ip.DestinationAddress(), 0) && u.Checksum() != 0 && len(u.Payload()) == 0 {
				t.Error("a question with a wrong checksum")
			}
			dnsAsked.Add(1)
			var m dnsmessage.Message
			if err := m.Unpack(u.Payload()); err != nil {
				t.Error(err)
				continue
			}
			m.Response, m.Additionals = true, nil
			if m.Questions[0].Type == dnsmessage.TypeA {
				m.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: m.Questions[0].Name, Class: m.Questions[0].Class, TTL: 1}, Body: &dnsmessage.AResource{A: [4]byte{203, 0, 113, 9}}}}
			}
			raw, _ := m.Pack()
			_, _ = d.Write([][]byte{answerFrom(ip, u, raw)}, 16)
		}
	}()

	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DialContext: apps.DialContext}}
	get := func(host string) (string, error) {
		res, err := client.Get("http://" + net.JoinHostPort(host, port))
		if err != nil {
			return "", err
		}
		defer res.Body.Close()
		raw, err := io.ReadAll(res.Body)
		return string(raw), err
	}
	for _, host := range []string{"site.test", "Login.Site.test"} {
		if page, err := get(host); err != nil || page != big {
			t.Fatalf("%s: %d bytes, %v", host, len(page), err)
		}
	}
	res, err := client.Post("http://"+net.JoinHostPort("site.test", port), "", strings.NewReader(big))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := io.ReadAll(res.Body); len(got) != len(big)/100_000 {
		t.Errorf("sent: the site has got %d of 20 parts", len(got))
	}
	if n := toSite.Load(); n != 0 || dnsAsked.Load() != 0 {
		t.Errorf("the tunnel carried %d packets and %d questions of the site's", n, dnsAsked.Load())
	}

	// A name that only ends alike, and one that is not found past the tunnel, go through it.
	for _, host := range []string{"notsite.test", "dead.test"} {
		ips, err := apps.LookupHost(host)
		if err != nil { // the first answer about a dead one is a failure, and the system asks again
			ips, err = apps.LookupHost(host)
		}
		if err != nil || len(ips) != 1 || ips[0] != "203.0.113.9" {
			t.Errorf("%s: %v %v", host, ips, err)
		}
	}

	// Encrypted DNS at the invented address is refused at once, not waited for.
	start := time.Now()
	if c, err := apps.DialContextTCPAddrPort(context.Background(), netip.AddrPortFrom(DNS, 853)); err == nil {
		c.Close()
		t.Error("something answers for DNS over TLS")
	} else if time.Since(start) > 2*time.Second {
		t.Errorf("refused after %v", time.Since(start))
	}

	// An app that asks the real server itself is answered by it, not by DNS.
	c, err := apps.DialUDPAddrPort(netip.AddrPort{}, netip.MustParseAddrPort("10.66.66.1:53"))
	if err != nil {
		t.Fatal(err)
	}
	q := dnsmessage.Message{Header: dnsmessage.Header{ID: 7}, Questions: []dnsmessage.Question{{Name: dnsmessage.MustNewName("site.test."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}}}
	raw, _ := q.Pack()
	_, _ = c.Write(raw)
	_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
	if n, err := c.Read(make([]byte, 512)); err != nil || n == 0 {
		t.Errorf("the real server asked by its address: %v", err)
	}
}

func answerFrom(ip header.IPv4, u header.UDP, raw []byte) []byte {
	b := make([]byte, 16+28+len(raw))
	r := header.IPv4(b[16:])
	r.Encode(&header.IPv4Fields{TotalLength: uint16(len(r)), TTL: 64, Protocol: uint8(header.UDPProtocolNumber), SrcAddr: ip.DestinationAddress(), DstAddr: ip.SourceAddress()})
	r.SetChecksum(^r.CalculateChecksum())
	a := header.UDP(r.Payload())
	a.Encode(&header.UDPFields{SrcPort: 53, DstPort: u.SourcePort(), Length: uint16(len(a))})
	copy(a.Payload(), raw)
	sum := uint32(0) // by hand: the code under test uses the library's
	for _, part := range [][]byte{r[12:20], {0, 17}, a[4:6], a} {
		for i := 0; i+1 < len(part); i += 2 {
			sum += uint32(part[i])<<8 | uint32(part[i+1])
		}
		if len(part)%2 == 1 {
			sum += uint32(part[len(part)-1]) << 8
		}
	}
	for sum > 0xffff {
		sum = sum>>16 + sum&0xffff
	}
	a.SetChecksum(^uint16(sum))
	return b
}
