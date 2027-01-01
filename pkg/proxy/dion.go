package proxy

// The second transport: DION's TURN relay beside VK's.
//
// A guest of a DION room (dion.vc) is handed a TURN credential for the
// service's own relay, valid for twelve hours, and the relay forwards to any
// peer. It is taken as the VK calls' credentials are taken: enter, read, leave.
// The relay goes on serving the credential after the guest has left.
//
// The connections over it are a Proxy of their own (Proxy.side) with a pool,
// a bootstrap and a watchdog of their own, so that neither service's failure
// is the other's. What the two share is the traffic: one send queue, one
// receive queue and one group at the server. Every connection takes packets as
// fast as its relay carries them, which divides the traffic by speed in both
// directions with nothing deciding it. With VK switched off (no VKLink) the
// Proxy itself runs on DION.
//
// The entry's protocol is after github.com/kulikov0/whitelist-bypass
// (relay/dion) and github.com/prodject/VBridge, both GPL-3.0.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	fhttp "github.com/bogdanfinn/fhttp"
	"github.com/bogdanfinn/websocket"
	"github.com/google/uuid"
)

const (
	dionConns = 8
	// DIONMaxConns is the most the user may ask for: 40 allocations on one
	// credential were seen to work, and the pace table must seat them behind VK's.
	DIONMaxConns = 32
	// dionPaceKiB is one connection's pace each way, declared to the server for
	// the downlink. Over TCP a connection carried 10 Mbit/s without loss and
	// lost at 19 (2026-12-31); eight of these are 80 Mbit/s.
	dionPaceKiB = 1280
	dionUA      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36"
)

// dionAPI is swapped by tests.
var dionAPI = "https://api.dion.vc"

// DIONRoom reads a room's link (https://dion.vc/event/<room>, or the room's
// name alone) and returns the name.
func DIONRoom(link string) (string, error) {
	room := strings.TrimSpace(link)
	if strings.ContainsAny(room, ":/") {
		u, err := url.Parse(room)
		if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, "dion.vc") || !strings.HasPrefix(u.Path, "/event/") {
			return "", errors.New("нужна ссылка вида https://dion.vc/event/…")
		}
		room = strings.TrimSuffix(strings.TrimPrefix(u.Path, "/event/"), "/")
	}
	if room == "" || len(room) > 256 || strings.Trim(room, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_") != "" {
		return "", errors.New("нужна ссылка вида https://dion.vc/event/…")
	}
	return room, nil
}

// overDION is cfg for a Proxy that runs on DION alone, its connections
// numbered from base: the numbers are shared with VK's at the server and in
// the pace table.
func (cfg Config) overDION(base int) Config {
	cfg.dion, cfg.connBase = true, base
	cfg.NumConns = dionConns
	if cfg.DIONConns > 0 {
		cfg.NumConns = min(cfg.DIONConns, DIONMaxConns)
	}
	cfg.CredPoolSize = 2 // one credential seats them all, one in reserve
	cfg.VKLink, cfg.CredCachePath, cfg.SeededTURN = "", cfg.DIONCachePath, nil
	cfg.HomeCall = "" // VK relays do not reach DION's, nor does a PC at home (home.go)
	cfg.TurnServer, cfg.TurnPort, cfg.TurnServers = "", "", nil
	return cfg
}

// addDION gives p its second transport.
func (p *Proxy) addDION(cfg Config) *Proxy {
	s := NewProxy(cfg.overDION(cfg.NumConns))
	s.main, s.sendCh, s.recvCh, s.asides = p, p.sendCh, p.recvCh, p.asides
	p.side.Store(s)
	return s
}

// fetchDION is the pool's fetch on this transport.
func (p *Proxy) fetchDION(bool, int) (string, *TURNCreds, error) {
	ctx, cancel := context.WithTimeout(p.ctx, 30*time.Second)
	defer cancel()
	start := time.Now()
	creds, err := getDIONCreds(ctx, p.config.DIONLink, p.config.UseUDP)
	if err != nil {
		log.Printf("dion: no credential after %s: %v", time.Since(start).Round(time.Millisecond), err)
		p.dionError.Store(err.Error())
		return "", nil, err
	}
	p.dionError.Store("")
	log.Printf("dion: a credential in %s, relay %s", time.Since(start).Round(time.Millisecond), creds.Address)
	return creds.Address, creds, nil
}

// getDIONCreds enters the room as a guest, reads the relay's credential and
// leaves. Its errors name the step, never the room.
func getDIONCreds(ctx context.Context, link string, udp bool) (*TURNCreds, error) {
	room, err := DIONRoom(link)
	if err != nil {
		return nil, fmt.Errorf("dion: %w", err)
	}
	dial := newSessionDialer(15*time.Second, nil).DialContext
	tr := &http.Transport{DialContext: dial, ForceAttemptHTTP2: true, TLSHandshakeTimeout: 10 * time.Second}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 15 * time.Second}

	var event struct {
		ID string `json:"id"`
	}
	if err := dionCall(ctx, client, "GET", "/conference/v1/events/slug/"+room, "", nil, &event); err != nil {
		return nil, fmt.Errorf("dion: room: %w", err)
	}
	var guest struct {
		Token string `json:"access_token"`
	}
	name := "Guest " + uuid.NewString()[:4]
	if err := dionCall(ctx, client, "POST", "/platform/v1/users/register/guest", "", map[string]string{"event_id": event.ID, "name": name}, &guest); err != nil {
		return nil, fmt.Errorf("dion: guest: %w", err)
	}
	session := uuid.NewString()
	var ticket struct {
		URL string `json:"url"`
	}
	if err := dionCall(ctx, client, "POST", "/conference/v1/connect/wss", guest.Token, map[string]string{"session_id": session}, &ticket); err != nil {
		return nil, fmt.Errorf("dion: ticket: %w", err)
	}
	u, err := url.Parse(ticket.URL)
	if err != nil || !strings.HasPrefix(dionAPI, "http://127.0.0.1:") && (u.Scheme != "wss" || !strings.HasSuffix(u.Hostname(), ".dion.vc")) {
		return nil, errors.New("dion: ticket: an unexpected address")
	}
	q := u.Query()
	q.Set("socket_version", "2.0")
	u.RawQuery = q.Encode()
	ws, _, err := (&websocket.Dialer{NetDialContext: dial, HandshakeTimeout: 10 * time.Second}).DialContext(ctx, u.String(),
		fhttp.Header{"Origin": {"https://dion.vc"}, "User-Agent": {dionUA}})
	if err != nil {
		return nil, fmt.Errorf("dion: signalling: %w", bareNetError(err))
	}
	defer ws.Close()
	defer context.AfterFunc(ctx, func() { ws.Close() })()
	ws.SetReadLimit(1 << 20)
	deadline := time.Now().Add(15 * time.Second)
	_ = ws.SetReadDeadline(deadline)
	_ = ws.SetWriteDeadline(deadline)
	for {
		var frame struct {
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := ws.ReadJSON(&frame); err != nil {
			return nil, fmt.Errorf("dion: signalling: %w", bareNetError(err))
		}
		switch frame.Method {
		case "server:notify:main:connected":
			if err := ws.WriteJSON(map[string]any{"jsonrpc": "2.0", "method": "client:main:request:subscribe:conference", "params": map[string]any{
				"event_id": event.ID, "conf_user_session_id": session, "main_user_session_id": nil,
				"product_version": "6.14.0", "subscription_version": "2.0",
			}}); err != nil {
				return nil, fmt.Errorf("dion: signalling: %w", bareNetError(err))
			}
		case "server:you_kicked":
			return nil, errors.New("dion: the room does not let guests in")
		case "server:you_joined":
			return dionCreds(ctx, frame.Params, udp)
		}
	}
}

// bareNetError drops the address from a dial's or a request's error: the
// signalling ticket is in it.
func bareNetError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

func dionCall(ctx context.Context, client *http.Client, method, path, token string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, _ := json.Marshal(in)
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, dionAPI+path, body)
	if err != nil {
		return errors.New("bad request")
	}
	for k, v := range map[string]string{
		"Origin": "https://dion.vc", "Referer": "https://dion.vc/", "User-Agent": dionUA, "Accept": "application/json",
		"X-Request-Id": uuid.NewString(), "d-platform": "web", "d-browser-type": "Chrome", "d-browser-version": "142.0.0.0",
		"d-device-type": "desktop", "d-os": "Windows", "d-os-version": "10",
	} {
		req.Header.Set(k, v)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return bareNetError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out); err != nil {
		return errors.New("an answer that is not JSON")
	}
	return nil
}

// dionCreds reads the relay for the leg in use out of the room's answer. Its
// name is resolved here: the pool knows relays by address, and a kept
// credential must work where the name no longer resolves.
func dionCreds(ctx context.Context, raw json.RawMessage, udp bool) (*TURNCreds, error) {
	var joined struct {
		Servers []struct {
			URLs       []string `json:"urls"`
			Username   string   `json:"username"`
			Credential string   `json:"credential"`
		} `json:"ice_servers"`
	}
	if err := json.Unmarshal(raw, &joined); err != nil {
		return nil, errors.New("dion: the room's answer is not readable")
	}
	for _, s := range joined.Servers {
		for _, e := range s.URLs {
			addr, query, _ := strings.Cut(strings.TrimPrefix(e, "turn:"), "?")
			if !strings.HasPrefix(e, "turn:") || s.Username == "" || udp == strings.Contains(query, "transport=tcp") {
				continue
			}
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				host, port = addr, "3478"
			}
			ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
			if err != nil || len(ips) == 0 {
				return nil, fmt.Errorf("dion: the relay's name: %w", err)
			}
			at := net.JoinHostPort(ips[0].Unmap().String(), port)
			return &TURNCreds{Username: s.Username, Password: s.Credential, Address: at, Addresses: []string{at}}, nil
		}
	}
	return nil, errors.New("dion: the room named no relay")
}
