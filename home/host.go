// SPDX-License-Identifier: MIT

// privet@ndrei at home: the server on a PC behind a router. A phone reaches it through VK's
// relays as it reaches any other; where the PC is, it learns in a VK call (pkg/proxy/home.go).
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/stun/v3"
	"golang.org/x/crypto/curve25519"
	"golang.zx2c4.com/wireguard/device"

	"github.com/cacggghp/vk-turn-proxy/pkg/proxy"
	"github.com/cacggghp/vk-turn-proxy/server/core/server"
)

var version = "dev" // -ldflags "-X main.version=…"

// person is one device; one link is one device.
type person struct {
	Name string `json:"name"`
	Key  string `json:"key"` // its private key, base64: the link is shown again from it
	IP   string `json:"ip"`
}

// saved is home.json. The keys in it are the whole access.
type saved struct {
	Key    string   `json:"key"`
	Call   string   `json:"call"`
	Port   int      `json:"port"`
	LAN    bool     `json:"lan"`
	People []person `json:"people"`
}

type host struct {
	file string

	mu   sync.Mutex
	s    saved
	fail string

	tun    *netTun
	dev    *device.Device
	pc     *outerConn
	outer  atomic.Pointer[netip.AddrPort]
	inCall atomic.Bool
}

func newKey() string {
	k := make([]byte, 32)
	_, _ = rand.Read(k)
	k[0] &= 248
	k[31] = k[31]&127 | 64
	return base64.StdEncoding.EncodeToString(k)
}

func public(key string) string {
	k, _ := base64.StdEncoding.DecodeString(key)
	p, err := curve25519.X25519(k, curve25519.Basepoint)
	if err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(p)
}

func hexKey(b64 string) string {
	k, _ := base64.StdEncoding.DecodeString(b64)
	return hex.EncodeToString(k)
}

func openHost(dir string) (*host, error) {
	h := &host{file: filepath.Join(dir, "home.json")}
	raw, err := os.ReadFile(h.file)
	switch {
	case errors.Is(err, os.ErrNotExist):
		h.s = saved{Key: newKey(), Port: 56000}
	case err != nil:
		return nil, err
	default: // a file that does not read is not replaced: every phone's access is in it
		if err := json.Unmarshal(raw, &h.s); err != nil || public(h.s.Key) == "" {
			return nil, fmt.Errorf("файл настроек повреждён: %s", h.file)
		}
	}
	return h, h.save()
}

func (h *host) save() error {
	raw, _ := json.MarshalIndent(h.s, "", " ")
	if err := os.WriteFile(h.file+".new", raw, 0o600); err != nil {
		return err
	}
	return os.Rename(h.file+".new", h.file)
}

// run serves until ctx ends.
func (h *host) run(ctx context.Context) error {
	c, err := net.ListenUDP("udp4", &net.UDPAddr{Port: h.s.Port})
	if err != nil { // the port is taken: any other does, the router chooses its own anyway
		if c, err = net.ListenUDP("udp4", nil); err != nil {
			return err
		}
	}
	_ = c.SetReadBuffer(4 << 20)
	_ = c.SetWriteBuffer(4 << 20)
	h.pc = &outerConn{UDPConn: c, told: h.setOuter, seen: map[netip.AddrPort]*visitor{}}
	defer c.Close()

	if h.tun, err = newNetTun(); err != nil {
		return err
	}
	h.tun.lan.Store(h.s.LAN)
	b := &loopback{}
	dev := device.NewDevice(h.tun, b, &device.Logger{Verbosef: device.DiscardLogf, Errorf: func(f string, a ...any) { log.Printf("wireguard: "+f, a...) }})
	defer dev.Close()
	if err := dev.IpcSet("private_key=" + hexKey(h.s.Key) + "\n"); err != nil {
		return err
	}
	if err := dev.Up(); err != nil {
		return err
	}
	h.mu.Lock()
	h.dev = dev
	for _, p := range h.s.People {
		err = errors.Join(err, h.admit(p))
	}
	h.mu.Unlock()
	if err != nil {
		return err
	}
	go server.Run(ctx, h.pc, []string{"-srtp", "-connect", b.c.LocalAddr().String()})
	go h.pc.keep(ctx)
	h.meet(ctx)
	return nil
}

func (h *host) admit(p person) error {
	return h.dev.IpcSet("public_key=" + hexKey(public(p.Key)) + "\nreplace_allowed_ips=true\nallowed_ip=" + p.IP + "/32\n")
}

// otherDNS looks VK's names up at public servers, where the PC's own does not know them.
func otherDNS(ctx context.Context) {
	if ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", "calls.okcdn.ru"); err == nil && len(ips) > 0 && ips[0].Unmap().IsGlobalUnicast() {
		return
	}
	found := map[string][]string{}
	for _, name := range []string{"calls.okcdn.ru", "calls.myteam.mail.ru"} {
		for _, server := range []string{"77.88.8.8:53", "1.1.1.1:53"} {
			r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, network, server)
			}}
			ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
			ips, err := r.LookupNetIP(ctx, "ip4", name)
			cancel()
			if err == nil && len(ips) > 0 {
				for _, ip := range ips {
					found[name] = append(found[name], ip.Unmap().String())
				}
				break
			}
		}
	}
	if len(found) > 0 {
		proxy.SetVKHostIPs(found)
	}
}

// meet keeps the PC in its call; a call that is gone is replaced, and the links with it.
func (h *host) meet(ctx context.Context) {
	otherDNS(ctx)
	for wait := time.Second; ctx.Err() == nil; {
		h.mu.Lock()
		call := h.s.Call
		h.mu.Unlock()
		if call == "" {
			made, err := proxy.CreateWorkspaceCall()
			if err != nil {
				h.setFail("Не удаётся создать звонок VK. Проверьте интернет.")
				select {
				case <-ctx.Done():
				case <-time.After(wait):
				}
				wait = min(2*wait, time.Minute)
				continue
			}
			log.Printf("home: a new call")
			h.mu.Lock()
			h.s.Call = made
			err = h.save()
			h.mu.Unlock()
			if err != nil {
				log.Printf("home: %v", err)
			}
			continue
		}
		wait = time.Second
		r := &proxy.Home{Link: call, Knock: h.pc.knock, Stun: h.pc.askAt,
			Addr: func() (netip.AddrPort, bool) {
				if a := h.outer.Load(); a != nil {
					return *a, true
				}
				return netip.AddrPort{}, false
			},
			State: func(in bool) {
				h.inCall.Store(in)
				if in {
					h.setFail("")
				}
			},
		}
		if err := r.Run(ctx); errors.Is(err, proxy.ErrHomeCallGone) {
			log.Printf("home: the call is gone, the phones need new links")
			h.mu.Lock()
			h.s.Call = ""
			h.mu.Unlock()
		}
	}
}

func (h *host) setFail(s string) { h.mu.Lock(); h.fail = s; h.mu.Unlock() }

func (h *host) setOuter(a netip.AddrPort) {
	old := h.outer.Swap(&a)
	ip := a.Addr()
	h.tun.outer.Store(&ip)
	if old == nil || old.Addr() != ip {
		log.Printf("home: the outer address is known (changed: %v)", old != nil)
	}
}

func (h *host) add(name string) (person, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.dev == nil {
		return person{}, errors.New("программа ещё запускается")
	}
	taken := map[string]bool{}
	for _, p := range h.s.People {
		taken[p.IP] = true
	}
	for i := 2; i < 255; i++ {
		ip := "10.77.0." + strconv.Itoa(i)
		if taken[ip] {
			continue
		}
		if name = tidy(name); name == "" {
			name = "Устройство " + strconv.Itoa(i-1)
		}
		if h.named(name, "") {
			return person{}, errTaken
		}
		p := person{Name: name, Key: newKey(), IP: ip}
		h.s.People = append(h.s.People, p)
		return p, errors.Join(h.save(), h.admit(p))
	}
	return person{}, errors.New("свободных адресов не осталось")
}

var errTaken = errors.New("Устройство с таким именем уже есть. Выберите другое имя.")

// tidy makes a name of what was typed: one line, 40 letters at most.
func tidy(name string) string {
	r := []rune(strings.Join(strings.Fields(name), " "))
	return strings.TrimSpace(string(r[:min(len(r), 40)]))
}

// named tells whether another device has the name. Under mu.
func (h *host) named(name, butIP string) bool {
	return slices.ContainsFunc(h.s.People, func(p person) bool { return p.IP != butIP && strings.EqualFold(p.Name, name) })
}

// rename changes the name alone: the code and the connection stay.
func (h *host) rename(ip, name string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if name = tidy(name); name == "" {
		return errors.New("Введите имя.")
	}
	if h.named(name, ip) {
		return errTaken
	}
	for i := range h.s.People {
		if h.s.People[i].IP == ip {
			h.s.People[i].Name = name
		}
	}
	return h.save()
}

func (h *host) remove(ip string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i, p := range h.s.People {
		if p.IP == ip {
			h.s.People = append(h.s.People[:i:i], h.s.People[i+1:]...)
			return errors.Join(h.dev.IpcSet("public_key="+hexKey(public(p.Key))+"\nremove=true\n"), h.save())
		}
	}
	return nil
}

func (h *host) setLAN(on bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.s.LAN = on
	h.tun.lan.Store(on)
	return h.save()
}

// link is the apps' ordinary settings link (server/privet.py, build_link) with the call in it.
func (h *host) link(p person) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	a := h.outer.Load()
	if h.s.Call == "" || a == nil {
		return "", errors.New("ещё не готово: программа подключается к VK")
	}
	raw, err := json.Marshal(map[string]any{"version": 1, "type": "connection", "settings": map[string]any{
		"serverName": "Дом", "peerAddress": a.String(), "homeCall": h.s.Call,
		"peerPublicKey": public(h.s.Key), "privateKey": p.Key, "tunnelAddress": p.IP + "/24",
		"dnsServers": "1.1.1.1, 77.88.8.8", "numConnections": 30, "useSrtp": true, "useDTLS": true, "vkLink": "", "vkAuth": true,
	}})
	return "privetandrei://import?data=" + base64.RawURLEncoding.EncodeToString(raw), err
}

// visit is what WireGuard knows of one device.
type visit struct {
	person
	Last     time.Time // of the handshake; one every two minutes while it is connected
	Down, Up int64     // as the phone sees them
}

func (v visit) online() bool { return time.Since(v.Last) < 3*time.Minute }

type status struct {
	Ready bool
	Fail  string
	LAN   bool
	Seen  []visit
}

func (h *host) status() status {
	h.mu.Lock()
	defer h.mu.Unlock()
	st := status{Ready: h.inCall.Load() && h.outer.Load() != nil, Fail: h.fail, LAN: h.s.LAN}
	by := map[string]*visit{}
	for _, p := range h.s.People {
		st.Seen = append(st.Seen, visit{person: p})
	}
	for i := range st.Seen {
		by[hexKey(public(st.Seen[i].Key))] = &st.Seen[i]
	}
	if h.dev == nil {
		return st
	}
	said, err := h.dev.IpcGet()
	if err != nil {
		return st
	}
	v := &visit{}
	for sc := bufio.NewScanner(strings.NewReader(said)); sc.Scan(); {
		k, x, _ := strings.Cut(sc.Text(), "=")
		n, _ := strconv.ParseInt(x, 10, 64)
		switch k {
		case "public_key":
			if v = by[x]; v == nil {
				v = &visit{}
			}
		case "last_handshake_time_sec":
			if n > 0 {
				v.Last = time.Unix(n, 0)
			}
		case "tx_bytes":
			v.Down = n
		case "rx_bytes":
			v.Up = n
		}
	}
	return st
}

// outerConn is the one socket the PC has towards the relays. The server reads and writes
// through it; besides, it asks for its own outer address and writes to the relays first.
type outerConn struct {
	*net.UDPConn
	told   func(netip.AddrPort)
	server atomic.Pointer[net.UDPAddr]

	mu   sync.Mutex
	seen map[netip.AddrPort]*visitor
}

type visitor struct{ heard, wrote time.Time }

func poke() []byte { return stun.MustBuild(stun.TransactionID, stun.BindingRequest).Raw }

func (c *outerConn) ReadFrom(b []byte) (int, net.Addr, error) {
	for {
		n, a, err := c.ReadFromUDP(b)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return 0, nil, err
			}
			continue // Windows tells here of a peer's closed port
		}
		if n > 0 && b[0] < 20 { // neither DTLS nor RTP: an answer about our address, at most
			if s := c.server.Load(); s != nil && s.IP.Equal(a.IP) && s.Port == a.Port {
				m := &stun.Message{Raw: append([]byte(nil), b[:n]...)}
				var x stun.XORMappedAddress
				if m.Decode() == nil && x.GetFrom(m) == nil && x.IP.To4() != nil {
					ip, _ := netip.AddrFromSlice(x.IP.To4())
					c.told(netip.AddrPortFrom(ip, uint16(x.Port)))
				}
			}
			continue
		}
		c.mu.Lock()
		if v := c.seen[a.AddrPort()]; v != nil {
			v.heard = time.Now()
		}
		c.mu.Unlock()
		return n, a, nil
	}
}

func (c *outerConn) WriteTo(b []byte, a net.Addr) (int, error) {
	u := a.(*net.UDPAddr)
	c.mu.Lock()
	if v := c.seen[u.AddrPort()]; v != nil {
		v.wrote = time.Now()
	}
	c.mu.Unlock()
	return c.WriteToUDP(b, u)
}

// askAt asks this server for our outer address, now and in keep.
func (c *outerConn) askAt(server string) {
	if a, err := net.ResolveUDPAddr("udp4", server); err == nil {
		c.server.Store(a)
		_, _ = c.WriteToUDP(poke(), a)
	}
}

const maxVisitors = 2000 // 30 connections a phone; a flood of candidates ends here

// knock opens our router for a relay by writing to it first.
func (c *outerConn) knock(a netip.AddrPort) {
	c.mu.Lock()
	if c.seen[a] == nil && len(c.seen) < maxVisitors {
		c.seen[a] = &visitor{heard: time.Now()}
	}
	known := c.seen[a] != nil
	c.mu.Unlock()
	if !known {
		return
	}
	go func() {
		for _, d := range []time.Duration{0, 200 * time.Millisecond, 500 * time.Millisecond, time.Second} {
			time.Sleep(d)
			_, _ = c.WriteToUDPAddrPort(poke(), a)
		}
	}()
}

// keep holds the router open for the connections that are silent, and our address known.
func (c *outerConn) keep(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for i := 0; ; i++ {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if s := c.server.Load(); s != nil && (i%4 == 0) {
			_, _ = c.WriteToUDP(poke(), s)
		}
		var silent []netip.AddrPort
		c.mu.Lock()
		for a, v := range c.seen {
			if time.Since(v.heard) > 3*time.Minute { // the server gives such a one up as well
				delete(c.seen, a)
			} else if time.Since(v.wrote) > 20*time.Second && time.Since(v.heard) > 20*time.Second {
				silent = append(silent, a)
				v.wrote = time.Now()
			}
		}
		c.mu.Unlock()
		for _, a := range silent {
			_, _ = c.WriteToUDPAddrPort(poke(), a)
		}
	}
}
