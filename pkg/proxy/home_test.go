package proxy

import (
	"net"
	"testing"
	"time"

	fhttp "github.com/bogdanfinn/fhttp"
	"github.com/bogdanfinn/websocket"
)

func TestOpenAddr(t *testing.T) {
	for s, want := range map[string]bool{
		"203.0.113.5:50000": true, "192.168.1.1:53": false, "10.0.0.1:53": false, "127.0.0.1:53": false, "224.0.0.1:53": false,
		"0.0.0.0:1": false, "203.0.113.5:0": false, "[2001:db8::1]:53": false, "203.0.113.5": false, "": false,
	} {
		if _, ok := openAddr(s); ok != want {
			t.Errorf("%q: %v", s, ok)
		}
	}
}

// The guest answers the call's pings also when the deadline of his last word has passed.
func TestHomeCallAnswersLatePing(t *testing.T) {
	pong := make(chan string, 1)
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &fhttp.Server{Handler: fhttp.HandlerFunc(func(w fhttp.ResponseWriter, r *fhttp.Request) {
		c, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		_ = c.WriteMessage(websocket.TextMessage, []byte("ping"))
		_, raw, _ := c.ReadMessage()
		pong <- string(raw)
	})}
	go srv.Serve(l)
	defer srv.Close()
	ws, _, err := websocket.DefaultDialer.Dial("ws://"+l.Addr().String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	_ = ws.SetWriteDeadline(time.Now().Add(-time.Second))
	go (&callGuest{ws: ws}).hear()
	select {
	case s := <-pong:
		if s != "pong" {
			t.Fatalf("%q", s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no pong")
	}
}
