package proxy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	fhttp "github.com/bogdanfinn/fhttp"
	"github.com/bogdanfinn/fhttp/httptest"
	"github.com/bogdanfinn/websocket"
)

func TestDIONRoom(t *testing.T) {
	for in, want := range map[string]string{
		"https://dion.vc/event/my_room":     "my_room",
		" https://dion.vc/event/My-1/?a=b ": "My-1",
		"room":                              "room",
		"http://dion.vc/event/x":            "",
		"https://evil.example/event/x":      "",
		"https://dion.vc@evil.example/x":    "",
		"https://dion.vc/event/a%2Fb":       "",
		"https://dion.vc/event/":            "",
		"a b":                               "",
		"":                                  "",
	} {
		got, err := DIONRoom(in)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("DIONRoom(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

// fakeDION plays the service's entry: the room, the guest, the ticket and the
// signalling up to the relay's credential. The relay's host is an address, so
// that no resolver is asked.
func fakeDION(t *testing.T, status int) {
	mux := fhttp.NewServeMux()
	srv := httptest.NewServer(mux)
	say := func(w fhttp.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) }
	mux.HandleFunc("/conference/v1/events/slug/room", func(w fhttp.ResponseWriter, r *fhttp.Request) {
		w.WriteHeader(status)
		say(w, map[string]string{"id": "event-1"})
	})
	mux.HandleFunc("/platform/v1/users/register/guest", func(w fhttp.ResponseWriter, r *fhttp.Request) {
		say(w, map[string]string{"access_token": "guest-token"})
	})
	mux.HandleFunc("/conference/v1/connect/wss", func(w fhttp.ResponseWriter, r *fhttp.Request) {
		if r.Header.Get("Authorization") != "Bearer guest-token" {
			w.WriteHeader(401)
			return
		}
		say(w, map[string]string{"url": "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws?ticket=1"})
	})
	mux.HandleFunc("/ws", func(w fhttp.ResponseWriter, r *fhttp.Request) {
		c, err := (&websocket.Upgrader{CheckOrigin: func(*fhttp.Request) bool { return true }}).Upgrade(w, r, nil)
		if err != nil || r.URL.Query().Get("socket_version") != "2.0" || r.URL.Query().Get("ticket") != "1" {
			t.Errorf("signalling: %v, query %q", err, r.URL.RawQuery)
			return
		}
		defer c.Close()
		_ = c.WriteJSON(map[string]any{"method": "server:notify:main:connected"})
		var sub struct {
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		if err := c.ReadJSON(&sub); err != nil || sub.Params["event_id"] != "event-1" {
			t.Errorf("subscribe: %v %+v", err, sub)
		}
		_ = c.WriteJSON(map[string]any{"method": "server:something:else"})
		_ = c.WriteJSON(map[string]any{"method": "server:you_joined", "params": map[string]any{"ice_servers": []any{map[string]any{
			"urls": []string{"stun:192.0.2.1:3478", "turn:192.0.2.1:3478", "turn:192.0.2.1:443?transport=tcp"}, "username": futureUser("dion"), "credential": "pw",
		}}}})
		_, _, _ = c.ReadMessage() // until the guest leaves
	})
	old := dionAPI
	dionAPI = srv.URL
	t.Cleanup(func() { dionAPI = old; srv.CloseClientConnections(); srv.Close() })
}

func TestDIONCreds(t *testing.T) {
	fakeDION(t, 200)
	for udp, want := range map[bool]string{false: "192.0.2.1:443", true: "192.0.2.1:3478"} {
		c, err := getDIONCreds(context.Background(), "https://dion.vc/event/room", udp)
		if err != nil {
			t.Fatal(err)
		}
		if c.Address != want || len(c.Addresses) != 1 || c.Password != "pw" {
			t.Errorf("udp %v: relay %s %v, want %s", udp, c.Address, c.Addresses, want)
		}
	}
}

func TestDIONCredsRefused(t *testing.T) {
	fakeDION(t, 404)
	_, err := getDIONCreds(context.Background(), "https://dion.vc/event/room", false)
	if err == nil || !strings.Contains(err.Error(), "404") || strings.Contains(err.Error(), "slug") {
		t.Errorf("a room that is not there: %v", err)
	}
}

func dionTestProxy(t *testing.T, cfg Config) *Proxy {
	t.Helper()
	cfg.PeerAddr = "127.0.0.1:9"
	p := NewProxy(cfg)
	t.Cleanup(func() { p.StopWithTimeout(5 * time.Second) })
	return p
}

func TestDIONBesideVK(t *testing.T) {
	p := dionTestProxy(t, Config{VKLink: "https://vk.ru/call/join/x", DIONLink: "room", UseSrtp: true, NumConns: 30, TurnServers: []string{"192.0.2.9:3478"}})
	s := p.side.Load()
	if s == nil || s.main != p || s.config.connBase != 30 || s.config.NumConns != dionConns || len(s.lastRxAt) != 30+dionConns {
		t.Fatalf("the side: %+v", s)
	}
	if p.config.dion || s.side.Load() != nil {
		t.Fatal("VK's half took itself for DION, or DION has a side of its own")
	}

	// One queue each way: what WireGuard sends a DION connection may take, and
	// what one brings WireGuard receives.
	if err := p.SendPacket([]byte("up")); err != nil {
		t.Fatal(err)
	}
	if it := <-s.sendCh; string(it.buf) != "up" {
		t.Errorf("the side took %q", it.buf)
	}
	s.recvCh <- rxItem{[]byte("down"), 31}
	buf := make([]byte, 16)
	if n, err := p.ReceivePacket(buf); err != nil || string(buf[:n]) != "down" {
		t.Errorf("received %q, %v", buf[:n], err)
	}

	// The relay has no quota, its own pace, and not VK's override list.
	c := &TURNCreds{Username: futureUser("d"), Address: "192.0.2.1:443", Addresses: []string{"192.0.2.1:443"}}
	s.credPool.fetch = func(bool, int) (string, *TURNCreds, error) { return c.Address, c, nil }
	for i := 30; i < 30+dionConns+4; i++ { // more than VK's ten
		addr, _, _, _, err := s.resolveTURNAddr(context.Background(), i, false)
		if err != nil || addr != c.Address {
			t.Fatalf("conn %d: %s, %v", i, addr, err)
		}
	}
	if kib, ok := connRelayPace(30); !ok || kib != dionPaceKiB {
		t.Errorf("pace %d, %v", kib, ok)
	}
	s.OnPathChange()
	if left, _, _ := s.credPool.saturationSnapshot(); left != 0 {
		t.Errorf("a path change benched %d DION credentials", left)
	}

	// The same group as VK's connections, under the side's own number.
	var wire helloSink
	s.sendGroupHello(&wire, 31, 7)
	if len(wire) == 0 || string(wire[0]) != string(p.groupHelloBytes()) || s.groupHelloBytes() != nil {
		t.Errorf("the side's hello is not the tunnel's: %d writes", len(wire))
	}

	// What the side hears, the tunnel's watchdog knows.
	p.lastRecvTime.Store(1)
	s.noteHeard(time.Now())
	if p.lastRecvTime.Load() == 1 {
		t.Error("the tunnel's watchdog did not hear the side")
	}
}

type helloSink [][]byte

func (h *helloSink) Write(b []byte) (int, error) {
	*h = append(*h, append([]byte(nil), b...))
	return len(b), nil
}

func TestDIONBringsTheTunnelUp(t *testing.T) {
	p := dionTestProxy(t, Config{VKLink: "https://vk.ru/call/join/x", DIONLink: "room", UseSrtp: true, NumConns: 2})
	p.side.Load().signalBootstrapDone(errors.New("no room"))
	if err := p.WaitBootstrap(20 * time.Millisecond); err == nil || !strings.Contains(err.Error(), "timeout") {
		t.Fatalf("DION's failure ended the tunnel's start: %v", err)
	}
	q := dionTestProxy(t, Config{VKLink: "https://vk.ru/call/join/x", DIONLink: "room", UseSrtp: true, NumConns: 2})
	q.side.Load().signalBootstrapDone(nil)
	if err := q.WaitBootstrap(time.Second); err != nil {
		t.Fatal(err)
	}
	if q.firstSessionUp.Load() {
		t.Error("VK's half counts a session it never had")
	}
}

// VK dead for good: DION's connections run and are counted, and the stop joins
// them all.
func TestDIONWithoutVKsAnswer(t *testing.T) {
	p := dionTestProxy(t, Config{VKLink: "https://vk.ru/call/join/x", DIONLink: "room", UseSrtp: true, NumConns: 3})
	p.sessionHook = func(context.Context, int) error { return errors.New("VK is out") }
	up := make(chan int, 2*dionConns)
	p.side.Load().sessionHook = func(ctx context.Context, i int) error {
		p.side.Load().activeConns.Add(1)
		defer p.side.Load().activeConns.Add(-1)
		up <- i
		<-ctx.Done()
		return ctx.Err()
	}
	go p.Start()
	// The hook does not signal readiness, so the bootstrap's one connection is
	// what comes up here.
	select {
	case i := <-up:
		if i != 3 {
			t.Errorf("DION's first connection is number %d, want 3", i)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("DION waited for VK")
	}
	if st := p.GetStats(); st.ActiveConns != 1 || st.DIONConns != 1 {
		t.Errorf("active %d, through DION %d", st.ActiveConns, st.DIONConns)
	}
	done := make(chan struct{})
	go func() { p.Stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the stop did not join DION's half")
	}
}

func TestDIONAlone(t *testing.T) {
	p := dionTestProxy(t, Config{DIONLink: "room", UseSrtp: true, NumConns: 30})
	if !p.config.dion || p.side.Load() != nil || p.config.connBase != 0 || p.config.NumConns != dionConns || p.groupHelloBytes() == nil {
		t.Errorf("VK off: %+v", p.config)
	}
	p.dionError.Store("room: HTTP 404")
	if st := p.GetStats(); st.DIONError == "" {
		t.Error("the refusal does not reach the app")
	}
	for name, cfg := range map[string]Config{
		"off":    {VKLink: "x", UseSrtp: true},
		"WRAP-A": {VKLink: "x", DIONLink: "room", UseWrapA: true, WrapAPassword: "p"},
	} {
		if q := dionTestProxy(t, cfg); q.side.Load() != nil || q.config.dion {
			t.Error(fmt.Sprint(name, ": DION is on"))
		}
	}
}
