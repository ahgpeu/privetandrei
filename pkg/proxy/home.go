package proxy

// A server at home: a PC behind a router, with no address of its own to give in
// a settings link. The link names a WorkSpace call instead (Config.HomeCall).
//
// The PC sits in that call as a guest. A phone that wants a connection joins it
// too, and the two tell each other addresses: the PC its outer one, the phone
// that of the allocation it has just made. They go as the call's custom-data:
// transmit-data, which carries ICE candidates, is passed on only while there
// are two in the call, and a guest who vanished stays in it for a while.
// Then the PC writes FIRST, from the very socket its server listens on: that
// opens its router for the relay, whatever kind of NAT it is, and shows the
// phone the port the router chose — it differs from one peer to the next, so
// nobody can name it beforehand. From there on it is an ordinary connection.
//
// The PC makes no allocation of its own: VK polices each one at ~2 Mbit/s
// (uplinkpace.go), and one address at home would be the whole VPN's ceiling.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	neturl "net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	fhttp "github.com/bogdanfinn/fhttp"
	"github.com/bogdanfinn/websocket"
	"github.com/pion/stun/v3"
	"github.com/pion/turn/v5"
)

// homeError is a failure in words of ours alone.
type homeError string

func (e homeError) Error() string { return "home: " + string(e) }

// homeFailureForLog says err without a word of the service's.
func homeFailureForLog(err error) string {
	var h homeError
	if errors.As(err, &h) {
		return h.Error()
	}
	return "home: " + workspaceFailureForLog(err)
}

// callGuest is a guest who stays in the call to pass messages.
type callGuest struct {
	ws         *websocket.Conn
	callID     string
	g          *workspaceGuest
	turnServer string // answers a STUN question too

	mu  sync.Mutex
	seq int
}

// callEvent is what the two sides read of the call's messages.
type callEvent struct {
	Type          string `json:"type"`
	Notification  string `json:"notification"`
	Error         string `json:"error"`
	ParticipantID int64  `json:"participantId"`
	Data          struct {
		Home  string `json:"privetHome"`  // the PC's outer address
		Phone string `json:"privetPhone"` // a phone's allocation
	} `json:"data"`
}

func joinHomeCall(ctx context.Context, link string) (*callGuest, error) {
	kind, code := parseCallLink(link)
	if kind != callLinkWorkspace || code == "" {
		return nil, homeError("the call's link does not read")
	}
	g, err := workspaceGuestSession(generateName(), "calls/"+code)
	if err != nil {
		return nil, err
	}
	const step = "home (vchat.joinConversationByLink)"
	form := neturl.Values{
		"method": {"vchat.joinConversationByLink"}, "format": {"JSON"}, "application_key": {workspaceOKAppKey},
		"joinLink": {code}, "session_key": {g.sessionKey}, "anonymToken": {g.callToken},
		"isVideo": {"false"}, "protocolVersion": {"6"}, "capabilities": {"253F"},
	}
	r, err := workspacePost(workspaceOKEndpoint, "application/x-www-form-urlencoded", []byte(form.Encode()), g.ua)
	if err != nil {
		return nil, workspaceStep(step, err)
	}
	if err := okcdnAnswerError(r, step); err != nil {
		return nil, err
	}
	c := &callGuest{g: g}
	c.callID, _ = extractStrFromResp(r, "id")
	if a := parseTURNAddressesFromResp(r); len(a) > 0 {
		c.turnServer = a[0]
	}
	endpoint, _ := extractStrFromResp(r, "endpoint")
	u, err := neturl.Parse(endpoint)
	if err != nil || u.Scheme != "wss" || !strings.HasSuffix(u.Hostname(), ".okcdn.ru") {
		c.leave()
		return nil, homeError("the join answer names no signalling server")
	}
	q := u.Query()
	for k, v := range map[string]string{
		"platform": "WEB", "appVersion": "1.1", "version": "5", "device": "browser", "capabilities": "253F", "tgt": "join",
		"clientType": workspaceScalar(r, "client_type"), "deviceIdx": workspaceScalar(r, "device_idx"),
	} {
		q.Set(k, v)
	}
	u.RawQuery = q.Encode()
	named := newSessionDialer(10*time.Second, nil).DialContext
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := named(ctx, network, address)
		_, port, _ := net.SplitHostPort(address)
		list, _ := r["ws_ip_addresses"].([]any) // for a network whose DNS does not know the name
		for i := 0; err != nil && i < len(list) && i < 3 && ctx.Err() == nil; i++ {
			if ip, ok := list[i].(string); ok {
				conn, err = named(ctx, network, net.JoinHostPort(ip, port))
			}
		}
		return conn, err
	}
	c.ws, _, err = (&websocket.Dialer{NetDialContext: dial, HandshakeTimeout: 10 * time.Second}).
		DialContext(ctx, u.String(), fhttp.Header{"Origin": {"https://" + workspaceCallsHost}, "User-Agent": {g.ua}})
	if err != nil {
		c.leave()
		return nil, fmt.Errorf("home: signalling: %w", bareNetError(err)) // the address carries the token
	}
	c.ws.SetReadLimit(1 << 20)
	if err := c.say(`"command":"accept-call","mediaSettings":{"isAudioEnabled":false,"isVideoEnabled":false,"isScreenSharingEnabled":false}`); err != nil {
		c.leave()
		return nil, fmt.Errorf("home: signalling: %w", bareNetError(err))
	}
	return c, nil
}

func (c *callGuest) leave() {
	if c.ws != nil {
		_ = c.ws.Close()
	}
	if c.callID != "" {
		workspaceLeave(func() { workspaceHangup(c.callID, c.g.sessionKey, c.g.ua) })
	}
}

func (c *callGuest) say(body string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seq++
	return c.write(fmt.Sprintf(`{"sequence":%d,%s}`, c.seq, body))
}

// write: the deadline outlives its write, so each one sets its own. Under mu.
func (c *callGuest) write(s string) error {
	_ = c.ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return c.ws.WriteMessage(websocket.TextMessage, []byte(s))
}

// tell sends an address to one member of the call, or to all of them (to = 0).
func (c *callGuest) tell(to int64, key string, a netip.AddrPort) error {
	who := ""
	if to != 0 {
		who = fmt.Sprintf(`"participantId":%d,`, to)
	}
	return c.say(fmt.Sprintf(`"command":"custom-data",%s"data":{%q:%q}`, who, key, a))
}

// hear returns the call's next message. The server pings every few seconds.
func (c *callGuest) hear() (*callEvent, error) {
	for {
		_ = c.ws.SetReadDeadline(time.Now().Add(60 * time.Second))
		_, raw, err := c.ws.ReadMessage()
		if err != nil {
			return nil, bareNetError(err)
		}
		if string(raw) == "ping" {
			c.mu.Lock()
			err := c.write("pong")
			c.mu.Unlock()
			if err != nil {
				return nil, bareNetError(err)
			}
			continue
		}
		var e callEvent
		if json.Unmarshal(raw, &e) != nil {
			continue
		}
		if e.Type == "error" {
			return nil, homeError("the call answers " + strconv.Quote(e.Error))
		}
		return &e, nil
	}
}

// openAddr reads an address told in the call; only one of the open Internet is
// taken: the PC will write there.
func openAddr(s string) (netip.AddrPort, bool) {
	a, err := netip.ParseAddrPort(s)
	ip := a.Addr()
	return a, err == nil && a.Port() != 0 && ip.Is4() && ip.IsGlobalUnicast() && !ip.IsPrivate()
}

// ─── The PC ───────────────────────────────────────────────────────────────

// Home is the PC's side of the call.
type Home struct {
	Link  string
	Addr  func() (netip.AddrPort, bool) // the PC's outer address, once known
	Knock func(netip.AddrPort)          // write to this relay from the server's socket
	Stun  func(server string)           // a server that tells the outer address
	State func(inCall bool)
}

// ErrHomeCallGone: the call no longer lets anybody in; a new one means a new link.
var ErrHomeCallGone = errors.New("the call is closed")

// Run stays in the call until ctx ends or the call is gone.
func (h *Home) Run(ctx context.Context) error {
	refused, wait := 0, 2*time.Second
	for ctx.Err() == nil {
		c, err := joinHomeCall(ctx, h.Link)
		if err == nil {
			refused, wait = 0, 2*time.Second
			since := time.Now()
			h.Stun(c.turnServer)
			h.State(true)
			err = h.stay(ctx, c)
			c.leave()
			h.State(false)
			log.Printf("home: out of the call after %s: %v", time.Since(since).Round(time.Second), err)
		} else {
			log.Printf("home: the call is not joined: %s", homeFailureForLog(err))
			var r *workspaceRefusal
			if errors.As(err, &r) {
				if refused++; refused == 5 {
					return ErrHomeCallGone
				}
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
		if wait *= 2; wait > time.Minute {
			wait = time.Minute
		}
	}
	return ctx.Err()
}

func (h *Home) stay(ctx context.Context, c *callGuest) error {
	defer context.AfterFunc(ctx, func() { _ = c.ws.Close() })()
	// to everybody, as soon as it is known or has changed: the call may be silent by then
	left := make(chan struct{})
	defer close(left)
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		var said netip.AddrPort
		for {
			if a, ok := h.Addr(); ok && a != said {
				if c.tell(0, "privetHome", a) != nil {
					return // the call is broken: hear says so too
				}
				said = a
			}
			select {
			case <-left:
				return
			case <-t.C:
			}
		}
	}()
	for {
		e, err := c.hear()
		if err != nil {
			return err
		}
		if a, ok := openAddr(e.Data.Phone); ok {
			h.Knock(a)
		}
		if a, ok := h.Addr(); ok && (e.Notification == "participant-joined" || e.Notification == "registered-peer") {
			if err := c.tell(0, "privetHome", a); err != nil {
				return bareNetError(err)
			}
		}
	}
}

// ─── The phone ────────────────────────────────────────────────────────────

const (
	homeSeatIdle  = time.Minute     // the phone leaves the call when no connection has needed it this long
	homeSeatFloor = 5 * time.Second // between two failed joins
	homeAnswer    = 8 * time.Second // for the PC to answer
)

// homeFinder is one Proxy's way to its PC.
type homeFinder struct {
	link string

	mu     sync.Mutex
	seat   *homeSeat
	err    error
	failed time.Time
}

type homeSeat struct {
	c     *callGuest
	known chan struct{} // closed at the PC's first word
	gone  chan struct{}

	mu   sync.Mutex
	pid  int64
	addr netip.AddrPort
	used time.Time
}

func (f *homeFinder) sit(ctx context.Context) (*homeSeat, error) {
	f.mu.Lock() // the connections of one start share one seat
	defer f.mu.Unlock()
	if s := f.seat; s != nil {
		select {
		case <-s.gone:
		default:
			s.touch()
			return s, nil
		}
	}
	if time.Since(f.failed) < homeSeatFloor {
		return nil, f.err
	}
	c, err := joinHomeCall(ctx, f.link)
	if err != nil {
		f.err, f.failed = err, time.Now()
		return nil, err
	}
	s := &homeSeat{c: c, known: make(chan struct{}), gone: make(chan struct{}), used: time.Now()}
	f.seat = s
	go s.listen()
	go s.leaveWhenIdle()
	return s, nil
}

func (s *homeSeat) touch() { s.mu.Lock(); s.used = time.Now(); s.mu.Unlock() }

func (s *homeSeat) listen() {
	defer close(s.gone)
	for {
		e, err := s.c.hear()
		if err != nil {
			return
		}
		a, ok := openAddr(e.Data.Home)
		if !ok || e.ParticipantID == 0 {
			continue
		}
		s.mu.Lock()
		first := s.pid == 0
		s.pid, s.addr = e.ParticipantID, a
		s.mu.Unlock()
		if first {
			log.Printf("home: the PC is in the call")
			close(s.known)
		}
	}
}

func (s *homeSeat) leaveWhenIdle() {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-s.gone:
			s.c.leave()
			return
		case <-t.C:
			s.mu.Lock()
			idle := time.Since(s.used) > homeSeatIdle
			s.mu.Unlock()
			if idle {
				_ = s.c.ws.Close() // listen ends, and gone with it
			}
		}
	}
}

// homePeer returns the address the PC writes to this allocation from.
func (p *Proxy) homePeer(ctx context.Context, tc *turn.Client, relay net.PacketConn) (net.Addr, error) {
	s, err := p.home.sit(ctx)
	if err != nil {
		return nil, fmt.Errorf("home: %w", err)
	}
	limit := time.NewTimer(homeAnswer)
	defer limit.Stop()
	select {
	case <-s.known:
	case <-s.gone:
		return nil, homeError("the call broke off")
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-limit.C:
		return nil, homeError("the PC is not in the call")
	}
	own, err := netip.ParseAddrPort(relay.LocalAddr().String())
	if err != nil {
		return nil, fmt.Errorf("home: %w", err)
	}
	defer func() { _ = relay.SetReadDeadline(time.Time{}) }()
	buf := make([]byte, 1500)
	var allowed netip.Addr
	for try := range 8 {
		s.touch()
		s.mu.Lock()
		pid, addr := s.pid, s.addr
		s.mu.Unlock()
		if addr.Addr() != allowed {
			if err := tc.CreatePermission(net.UDPAddrFromAddrPort(addr)); err != nil {
				return nil, fmt.Errorf("home: permission: %w", err)
			}
			allowed = addr.Addr()
		}
		if try%3 == 0 {
			if err := s.c.tell(pid, "privetPhone", own); err != nil {
				return nil, fmt.Errorf("home: signalling: %w", bareNetError(err))
			}
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		_ = relay.SetReadDeadline(time.Now().Add(time.Second))
		n, from, err := relay.ReadFrom(buf)
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return nil, fmt.Errorf("home: %w", err)
		}
		if a, ok := from.(*net.UDPAddr); ok && stun.IsMessage(buf[:n]) && a.AddrPort().Addr().Unmap() == allowed {
			return a, nil
		}
	}
	return nil, homeError("the PC did not write")
}
