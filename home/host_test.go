package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"
	"gvisor.dev/gvisor/pkg/tcpip"

	"github.com/cacggghp/vk-turn-proxy/pkg/proxy"
	"github.com/cacggghp/vk-turn-proxy/pkg/turnbind"
)

func TestAllowed(t *testing.T) {
	n, err := newNetTun()
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	own := netip.MustParseAddr("203.0.113.9")
	n.outer.Store(&own)
	for ip, want := range map[string][2]bool{ // home network shut, open
		"8.8.8.8": {true, true}, "192.168.1.1": {false, true}, "10.0.0.5": {false, true}, "172.16.3.4": {false, true},
		"100.64.1.1": {false, true}, "203.0.113.9": {false, true}, "127.0.0.1": {false, false}, "169.254.169.254": {false, false},
		"0.0.0.0": {false, false}, "10.77.0.3": {false, false}, "224.0.0.251": {false, false}, "255.255.255.255": {false, false},
	} {
		for i, lan := range []bool{false, true} {
			n.lan.Store(lan)
			if got := n.allowed(tcpip.AddrFromSlice(net.ParseIP(ip).To4())); got != want[i] {
				t.Errorf("%s, home network open %v: %v", ip, lan, got)
			}
		}
	}
}

func TestSettingsKept(t *testing.T) {
	dir := t.TempDir()
	h, err := openHost(dir)
	if err != nil {
		t.Fatal(err)
	}
	h.s.People = []person{{"a", newKey(), "10.77.0.2"}}
	if err := h.save(); err != nil {
		t.Fatal(err)
	}
	again, err := openHost(dir)
	if err != nil || again.s.Key != h.s.Key || len(again.s.People) != 1 {
		t.Fatalf("%v %+v", err, again)
	}
	if err := os.WriteFile(h.file, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := openHost(dir); err == nil {
		t.Fatal("a broken file was replaced")
	}
}

func TestNames(t *testing.T) {
	h, err := openHost(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h.s.People = []person{{"Мама", newKey(), "10.77.0.2"}, {"Папа", newKey(), "10.77.0.3"}}
	if h.rename("10.77.0.3", " мама ") == nil || h.rename("10.77.0.3", " \n ") == nil {
		t.Error("a taken or an empty name went through")
	}
	if err := h.rename("10.77.0.2", "  Мамин\nтелефон  "); err != nil {
		t.Fatal(err)
	}
	again, err := openHost(filepath.Dir(h.file))
	if err != nil || again.s.People[0].Name != "Мамин телефон" || again.s.People[0].Key != h.s.People[0].Key || again.s.People[1].Name != "Папа" {
		t.Errorf("%v %+v", err, again.s.People)
	}
	if n := len([]rune(tidy(strings.Repeat("я", 99)))); n != 40 {
		t.Errorf("a name of %d letters", n)
	}
}

// phone is the app's transport with WireGuard in this process.
func phone(t *testing.T, h *host, p person, conns int) (*http.Client, *proxy.Proxy) {
	link, err := h.link(p)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(link, "privetandrei://import?data="))
	var l struct {
		Settings struct{ PeerAddress, HomeCall, PeerPublicKey, PrivateKey string }
	}
	if err := json.Unmarshal(raw, &l); err != nil {
		t.Fatal(err)
	}
	otherDNS(context.Background())
	own, err := proxy.CreateWorkspaceCall()
	if err != nil {
		t.Fatal(err)
	}
	pr := proxy.NewProxy(proxy.Config{PeerAddr: l.Settings.PeerAddress, HomeCall: l.Settings.HomeCall, VKLink: own, UseDTLS: true, UseSrtp: true, NumConns: conns, GOMAXPROCS: -1})
	t.Cleanup(pr.Stop)
	go pr.Start()
	if err := pr.WaitBootstrap(50 * time.Second); err != nil {
		t.Fatal(err)
	}
	tdev, n, err := netstack.CreateNetTUN([]netip.Addr{netip.MustParseAddr(p.IP)}, []netip.Addr{netip.MustParseAddr("1.1.1.1")}, 1280)
	if err != nil {
		t.Fatal(err)
	}
	dev := device.NewDevice(pr.WrapTUN(tdev), turnbind.NewTURNBind(pr), device.NewLogger(device.LogLevelError, "phone "))
	t.Cleanup(dev.Close)
	if err := dev.IpcSet("private_key=" + hexKey(l.Settings.PrivateKey) + "\npublic_key=" + hexKey(l.Settings.PeerPublicKey) + "\nendpoint=" + l.Settings.PeerAddress + "\nallowed_ip=0.0.0.0/0\npersistent_keepalive_interval=25\n"); err != nil {
		t.Fatal(err)
	}
	if err := dev.Up(); err != nil {
		t.Fatal(err)
	}
	return &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{DialContext: n.DialContext}}, pr
}

// TestLive goes through VK itself: HOME_LIVE=1 go test -run TestLive -v
func TestLive(t *testing.T) {
	if os.Getenv("HOME_LIVE") == "" {
		t.Skip("HOME_LIVE is not set")
	}
	h, err := openHost(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- h.run(ctx) }()
	defer func() { stop(); <-done }() // the last run's
	for end := time.Now().Add(20 * time.Second); !h.status().Ready; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("not ready: ", h.status().Fail)
		}
	}
	p, err := h.add("")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	web, pr := phone(t, h, p, 6)
	t.Logf("connected in %s", time.Since(start).Round(time.Millisecond))
	r, err := web.Get("http://example.com/")
	if err != nil {
		t.Fatal("internet: ", err)
	}
	body, _ := io.ReadAll(r.Body)
	r.Body.Close()
	t.Logf("a page of the internet with its name looked up: %d, %d bytes", r.StatusCode, len(body))

	// the home network, shut and then open
	var lan net.IP
	if c, err := net.Dial("udp4", "192.0.2.1:9"); err == nil {
		lan = c.LocalAddr().(*net.UDPAddr).IP
		c.Close()
	}
	l, err := net.Listen("tcp4", net.JoinHostPort(lan.String(), "0"))
	if err != nil {
		t.Fatal(err)
	}
	s := &httptest.Server{Listener: l, Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "home") })}}
	s.Start()
	defer s.Close()
	if _, err := web.Get(s.URL); err == nil {
		t.Error("the home network is open though it is shut")
	}
	if err := h.setLAN(true); err != nil {
		t.Fatal(err)
	}
	r, err = web.Get(s.URL)
	if err != nil {
		t.Fatal("home network: ", err)
	}
	r.Body.Close()
	time.Sleep(4 * time.Second)
	t.Logf("active connections %d; home sees %+v", pr.GetStats().ActiveConns, h.status().Seen[0].online())

	// the program starts again: another socket, another port at the router, a ghost in the call
	stop()
	<-done
	ctx2, stop2 := context.WithCancel(context.Background())
	defer stop2()
	h2, err := openHost(filepath.Dir(h.file))
	if err != nil {
		t.Fatal(err)
	}
	h2.s.Port = 0
	go func() { done <- h2.run(ctx2) }()
	start = time.Now()
	web.Timeout = 5 * time.Second
	for {
		web.CloseIdleConnections()
		if r, err := web.Get("http://example.com/"); err == nil {
			r.Body.Close()
			break
		}
		if time.Since(start) > 70*time.Second {
			t.Fatal("the phone has not found the PC again")
		}
	}
	t.Logf("found again in %s", time.Since(start).Round(time.Second))
	h = h2
	if err := h.remove(p.IP); err != nil {
		t.Fatal(err)
	}
	web.Timeout = 5 * time.Second
	web.CloseIdleConnections()
	if _, err := web.Get("http://example.com/"); err == nil {
		t.Error("a removed device still gets in")
	}
}

// TestPhone connects to a home that runs elsewhere, by its home.json:
// HOME_JSON=…/home.json go test -run TestPhone -v
func TestPhone(t *testing.T) {
	raw, err := os.ReadFile(os.Getenv("HOME_JSON"))
	if err != nil {
		t.Skip("HOME_JSON is not set")
	}
	h := &host{}
	if err := json.Unmarshal(raw, &h.s); err != nil {
		t.Fatal(err)
	}
	nowhere := netip.MustParseAddrPort("203.0.113.1:9") // the call must tell the true one
	h.outer.Store(&nowhere)
	start := time.Now()
	web, pr := phone(t, h, h.s.People[0], 6)
	r, err := web.Get("http://example.com/")
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	time.Sleep(3 * time.Second)
	t.Logf("a page in %s, %d connections", time.Since(start).Round(time.Millisecond), pr.GetStats().ActiveConns)
}
