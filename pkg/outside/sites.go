// SPDX-License-Identifier: MIT

package outside

// The sites that go past the VPN. The tunnel gives the system a DNS server of its own, DNS
// below, and reads the questions sent to it: a name of the list, or under one, is looked up
// past the tunnel and its addresses are remembered; packets to them go into the Stack, out
// through the phone's own network. Every other question goes on to the real server through
// the tunnel. So subdomains and addresses that change need no routes, which neither system
// changes under a running tunnel without breaking connections.
//
// An address of DNS's own for the system, and not the real server's, because browsers and
// Android know 1.1.1.1 and ask it encrypted, past any reading.
//
// shortcut: a site is known by its addresses, so another one on the same address (a CDN's)
// goes past the VPN with it; telling them apart would mean reading the TLS greeting.
//
// An address that does not answer past the VPN is reached through it: the connection is left
// unanswered, and the system's next SYN, a second or two later, goes into the tunnel.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/idna"
	"golang.zx2c4.com/wireguard/tun"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/checksum"
	"gvisor.dev/gvisor/pkg/tcpip/header"
)

// DNS is what the system is told to ask: an address of the range for tests (RFC 2544), nobody's.
var DNS = netip.MustParseAddr("198.18.0.53")

const (
	siteTTL   = 60                      // seconds an answer of ours is kept by the system
	lookupFor = 4 * time.Second         // a lookup past the tunnel takes at most; the system asks again after five
	dialFor   = 2500 * time.Millisecond // a connection past it: the system's SYNs go out after 0, 1 and 3 seconds
	awayFor   = 5 * time.Minute         // an address that has not answered is reached through the tunnel
	failedFor = time.Minute             // after one that failed the name goes through the tunnel
	writeHead = 16                      // room the devices want before a packet
	maxSites  = 200
)

// Names reads the user's list: a site per line, or with commas; an address copied from the
// browser will do. What it returns is the list as it is kept and shown.
func Names(text string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, f := range strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune(" \t\r\n,;", r) }) {
		name := f
		if _, rest, ok := strings.Cut(name, "://"); ok {
			name = rest
		}
		name, _, _ = strings.Cut(name, "/")
		name, _, _ = strings.Cut(name, ":")
		name = strings.TrimPrefix(strings.Trim(strings.ToLower(strings.TrimPrefix(name, "*.")), "."), "www.")
		ascii, err := idna.Lookup.ToASCII(name)
		if _, isIP := netip.ParseAddr(name); err != nil || !strings.Contains(ascii, ".") || isIP == nil || !hostname(ascii) {
			return nil, fmt.Errorf("«%s» не похоже на адрес сайта. Пример: gosuslugi.ru", f)
		}
		if !seen[ascii] {
			seen[ascii] = true
			out = append(out, name)
		}
	}
	if len(out) > maxSites {
		return nil, fmt.Errorf("сайтов %d, можно не больше %d", len(out), maxSites)
	}
	return out, nil
}

func hostname(s string) bool {
	for _, label := range strings.Split(s, ".") {
		if label == "" || len(label) > 63 || strings.Trim(label, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
			return false
		}
	}
	return len(s) <= 253
}

// Sites is one tunnel's list. A nil one, for an empty list, changes nothing.
type Sites struct {
	names  nameSet
	listed int
	lookup func(ctx context.Context, name string) ([]netip.Addr, error)
	server tcpip.Address // the real DNS server

	tun.Device // the system's
	out        *Stack
	ctx        context.Context
	cancel     context.CancelFunc

	mu     sync.RWMutex
	direct map[tcpip.Address]bool
	away   map[tcpip.Address]time.Time
	failed map[string]time.Time

	// The ports that asked DNS and not the real server by its own address: the answer's
	// source is set back for these alone.
	udpAsked, tcpAsked [1 << 16]atomic.Bool
	tcpPast            [1 << 16]atomic.Bool // the ports whose connection, by its last SYN, goes past the tunnel: it stays where it began
}

// New takes what Names returned and the services that are on, "@" with the ID; lookup finds IPv4 addresses past the tunnel.
func New(names []string, lookup func(ctx context.Context, name string) ([]netip.Addr, error)) *Sites {
	s := &Sites{names: nameSet{}, listed: len(names), lookup: lookup, direct: map[tcpip.Address]bool{}, away: map[tcpip.Address]time.Time{}, failed: map[string]time.Time{}}
	if len(names) == 0 {
		return nil
	}
	s.names.services(names)
	for _, n := range names {
		if ascii, err := idna.Lookup.ToASCII(n); err == nil && ascii != "" && n[0] != '@' {
			s.names[ascii] = true // the user's own word is the last
		}
	}
	s.server = tcpip.AddrFrom4([4]byte{1, 1, 1, 1})
	s.ctx, s.cancel = context.WithCancel(context.Background())
	return s
}

// Servers remembers the tunnel's DNS servers and returns what to tell the system instead.
func (s *Sites) Servers(real []string) []string {
	if s == nil {
		return real
	}
	for _, r := range real {
		if a, err := netip.ParseAddr(strings.TrimSpace(r)); err == nil && a.Is4() {
			s.server = tcpip.AddrFrom4(a.As4())
			break
		}
	}
	return []string{DNS.String()}
}

// Wrap puts the list into the tunnel's device d.
func (s *Sites) Wrap(d tun.Device) (tun.Device, error) {
	if s == nil {
		return d, nil
	}
	mtu, err := d.MTU()
	if err != nil {
		return nil, err
	}
	// The stack talks to an app in the same phone: small buffers are enough, and iOS gives the tunnel 50 MB for everything.
	s.out, err = NewStack(Options{MTU: mtu, TCPBuffer: 128 << 10, UDPBuffer: 4096, Allowed: func(to netip.AddrPort) bool { return to.Addr() != DNS },
		DialFor: dialFor, Silent: s.silent})
	if err != nil {
		return nil, err
	}
	s.Device = d
	go s.back(mtu)
	log.Printf("sites: %d entries of the list go past the VPN", s.listed)
	return s, nil
}

func (s *Sites) Close() error {
	s.cancel()
	_ = s.out.Close()
	return s.Device.Close()
}

// back carries the stack's packets to the system.
func (s *Sites) back(mtu int) {
	buf, size := [][]byte{make([]byte, writeHead+mtu)}, []int{0}
	for {
		if _, err := s.out.Read(buf, size, writeHead); err != nil {
			return
		}
		_, _ = s.Device.Write([][]byte{buf[0][:writeHead+size[0]]}, writeHead)
	}
}

// Read: a packet taken out of the tunnel has the size 0, which WireGuard skips.
func (s *Sites) Read(bufs [][]byte, sizes []int, offset int) (int, error) {
	n, err := s.Device.Read(bufs, sizes, offset)
	for i := 0; i < n; i++ {
		if s.take(bufs[i][offset : offset+sizes[i]]) {
			sizes[i] = 0
		}
	}
	return n, err
}

// take says whether an outgoing packet leaves the tunnel's way; a question to DNS that stays gets the real server's address.
func (s *Sites) take(pkt []byte) bool {
	ip := header.IPv4(pkt)
	if len(pkt) < header.IPv4MinimumSize || pkt[0]>>4 != 4 || !ip.IsValid(len(pkt)) {
		return false
	}
	to, dns := ip.DestinationAddress(), tcpip.AddrFrom4(DNS.As4())
	if asked, body := s.asks(ip); asked != nil && header.UDP(body).DestinationPort() == 53 && (to == dns || to == s.server) {
		port := header.UDP(body).SourcePort()
		asked[port].Store(to == dns)
		if to != dns {
			return false
		}
		if ip.TransportProtocol() == header.UDPProtocolNumber && s.answers(ip, body) {
			return true
		}
		readdress(ip, dns, s.server, ip.SetDestinationAddressWithChecksumUpdate)
		return false
	}
	if to != dns { // another port of it: refused by the stack, and the system asks plainly
		if !s.past(ip, to) {
			return false
		}
	}
	_, _ = s.out.Write([][]byte{pkt}, 0)
	return true
}

// past says whether a packet to an address that is not DNS's goes past the tunnel.
func (s *Sites) past(ip header.IPv4, to tcpip.Address) bool {
	s.mu.RLock()
	direct, silent := s.direct[to], time.Since(s.away[to]) < awayFor
	s.mu.RUnlock()
	if !direct {
		return false
	}
	switch ip.TransportProtocol() {
	case header.UDPProtocolNumber:
		return !silent
	case header.TCPProtocolNumber:
		t := header.TCP(ip.Payload())
		if ip.FragmentOffset() != 0 || len(t) < header.TCPMinimumSize {
			return !silent
		}
		if t.Flags()&(header.TCPFlagSyn|header.TCPFlagAck) == header.TCPFlagSyn {
			s.tcpPast[t.SourcePort()].Store(!silent)
		}
		return s.tcpPast[t.SourcePort()].Load()
	}
	return false // a ping: the stack would answer it itself
}

// silent is told of an address that has not answered past the tunnel.
func (s *Sites) silent(to netip.Addr) {
	s.mu.Lock()
	s.away[tcpip.AddrFrom4(to.As4())] = time.Now()
	s.mu.Unlock()
	log.Printf("sites: an address does not answer past the VPN: through it for now")
}

// asks returns where the packet's port is marked when it is one to or from port 53, and its transport part.
func (s *Sites) asks(ip header.IPv4) (*[1 << 16]atomic.Bool, []byte) {
	if ip.FragmentOffset() != 0 || ip.More() {
		return nil, nil
	}
	body := ip.Payload()
	mark := &s.udpAsked
	switch ip.TransportProtocol() {
	case header.UDPProtocolNumber:
		if len(body) < header.UDPMinimumSize {
			return nil, nil
		}
	case header.TCPProtocolNumber:
		if mark = &s.tcpAsked; len(body) < header.TCPMinimumSize {
			return nil, nil
		}
	default:
		return nil, nil
	}
	if u := header.UDP(body); u.DestinationPort() != 53 && u.SourcePort() != 53 { // the ports are in the same place in both
		return nil, nil
	}
	return mark, body
}

func readdress(ip header.IPv4, from, to tcpip.Address, set func(tcpip.Address)) {
	set(to)
	switch body := ip.Payload(); ip.TransportProtocol() {
	case header.UDPProtocolNumber:
		if u := header.UDP(body); u.Checksum() != 0 {
			u.UpdateChecksumPseudoHeaderAddress(from, to, true)
		}
	case header.TCPProtocolNumber:
		header.TCP(body).UpdateChecksumPseudoHeaderAddress(from, to, true)
	}
}

func (s *Sites) Write(bufs [][]byte, offset int) (int, error) {
	for _, b := range bufs {
		ip := header.IPv4(b[offset:])
		if len(ip) < header.IPv4MinimumSize || ip[0]>>4 != 4 || ip.SourceAddress() != s.server || !ip.IsValid(len(ip)) {
			continue
		}
		if asked, body := s.asks(ip); asked != nil && header.UDP(body).SourcePort() == 53 {
			if ip.TransportProtocol() == header.UDPProtocolNumber {
				s.learn(header.UDP(body).Payload())
			}
			if asked[header.UDP(body).DestinationPort()].Load() {
				readdress(ip, s.server, tcpip.AddrFrom4(DNS.As4()), ip.SetSourceAddressWithChecksumUpdate)
			}
		}
	}
	return s.Device.Write(bufs, offset)
}

// learn remembers the addresses in the tunnel's answer about a name of the list: one that
// could not be looked up past it may still be reached there.
func (s *Sites) learn(answer []byte) {
	var p dnsmessage.Parser
	if _, err := p.Start(answer); err != nil {
		return
	}
	q, err := p.Question()
	if err != nil || q.Type != dnsmessage.TypeA || !s.names.has(plain(q.Name)) || p.SkipAllQuestions() != nil {
		return
	}
	for {
		h, err := p.AnswerHeader()
		if err != nil {
			return
		}
		if h.Type != dnsmessage.TypeA {
			if p.SkipAnswer() != nil {
				return
			}
			continue
		}
		a, err := p.AResource()
		if err != nil {
			return
		}
		s.mu.Lock()
		s.direct[tcpip.AddrFrom4(a.A)] = true
		s.mu.Unlock()
	}
}

func plain(n dnsmessage.Name) string { return strings.ToLower(strings.TrimSuffix(n.String(), ".")) }

// answers a question about a site of the list itself, and says whether it does.
func (s *Sites) answers(ip header.IPv4, body []byte) bool {
	var p dnsmessage.Parser
	h, err := p.Start(header.UDP(body).Payload())
	if err != nil || h.Response {
		return false
	}
	q, err := p.Question()
	if err != nil {
		return false
	}
	name := plain(q.Name)
	switch q.Type {
	case dnsmessage.TypeA, dnsmessage.TypeAAAA, 64, 65: // SVCB and HTTPS: they carry addresses too
	default:
		return false
	}
	if !s.names.has(name) {
		return false
	}
	s.mu.RLock()
	failed := time.Since(s.failed[name]) < failedFor
	s.mu.RUnlock()
	if failed {
		return false
	}
	reply := dnsmessage.Message{
		Header:    dnsmessage.Header{ID: h.ID, Response: true, RecursionDesired: h.RecursionDesired, RecursionAvailable: true},
		Questions: []dnsmessage.Question{q},
	}
	from := tcpip.FullAddress{Addr: ip.SourceAddress(), Port: header.UDP(body).SourcePort()}
	if q.Type != dnsmessage.TypeA { // nothing but IPv4 goes past the tunnel
		go s.reply(from, reply)
		return true
	}
	go func() {
		ctx, cancel := context.WithTimeout(s.ctx, lookupFor)
		defer cancel()
		found, err := s.lookup(ctx, name)
		if err == nil && len(found) == 0 {
			err = errors.New("no addresses")
		}
		s.mu.Lock()
		if err != nil {
			s.failed[name] = time.Now()
			reply.RCode = dnsmessage.RCodeServerFailure // the system asks again, and that question goes through the tunnel
			log.Printf("sites: a name is not found past the VPN (%v): through it for now", err)
		}
		for _, a := range found {
			s.direct[tcpip.AddrFrom4(a.As4())] = true
			reply.Answers = append(reply.Answers, dnsmessage.Resource{
				Header: dnsmessage.ResourceHeader{Name: q.Name, Class: q.Class, TTL: siteTTL},
				Body:   &dnsmessage.AResource{A: a.As4()},
			})
		}
		s.mu.Unlock()
		s.reply(from, reply)
	}()
	return true
}

// reply writes DNS's answer to the system.
func (s *Sites) reply(to tcpip.FullAddress, m dnsmessage.Message) {
	raw, err := m.Pack()
	if err != nil {
		return
	}
	dns := tcpip.AddrFrom4(DNS.As4())
	b := make([]byte, writeHead+header.IPv4MinimumSize+header.UDPMinimumSize+len(raw))
	ip := header.IPv4(b[writeHead:])
	ip.Encode(&header.IPv4Fields{TotalLength: uint16(len(ip)), TTL: 64, Protocol: uint8(header.UDPProtocolNumber), SrcAddr: dns, DstAddr: to.Addr})
	ip.SetChecksum(^ip.CalculateChecksum())
	u := header.UDP(ip.Payload())
	u.Encode(&header.UDPFields{SrcPort: 53, DstPort: to.Port, Length: uint16(len(u))})
	copy(u.Payload(), raw)
	u.SetChecksum(^u.CalculateChecksum(checksum.Checksum(raw, header.PseudoHeaderChecksum(header.UDPProtocolNumber, dns, to.Addr, uint16(len(u))))))
	_, _ = s.Device.Write([][]byte{b}, writeHead)
}
