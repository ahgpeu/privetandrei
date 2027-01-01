// SPDX-License-Identifier: MIT

//go:build darwin && cgo

package main

// The Mac program's window is mac/Home.swift; this is all it knows of the rest (mac/build.sh).

// #include <stdlib.h>
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"path/filepath"
	"time"
	"unsafe"
)

func main() {}

var (
	mac  *host
	stop context.CancelFunc
	done = make(chan struct{})
)

type seenByMac struct {
	Name   string `json:"name"`
	IP     string `json:"ip"`
	Online bool   `json:"online"`
	Down   int64  `json:"down"`
	Up     int64  `json:"up"`
	Link   string `json:"link"`
}

// homeDo does one thing for the window, a word and up to two values, and answers with the
// state as JSON. The window asks from one thread at a time.
//
//export homeDo
func homeDo(what, a, b *C.char) *C.char {
	x, y := C.GoString(a), C.GoString(b)
	var out struct {
		Error  string      `json:"error"`
		Ready  bool        `json:"ready"`
		Fail   string      `json:"fail"`
		LAN    bool        `json:"lan"`
		People []seenByMac `json:"people"`
	}
	var err error
	switch w := C.GoString(what); {
	case w == "start":
		log.SetOutput(&logFile{path: filepath.Join(x, "log.txt")})
		log.Printf("home: %s on macOS %s", version, y)
		if mac, err = openHost(x); err != nil {
			mac = nil
			break
		}
		var ctx context.Context
		ctx, stop = context.WithCancel(context.Background())
		go func() {
			defer close(done)
			if err := mac.run(ctx); err != nil {
				log.Printf("home: %v", err)
				mac.setFail("Программа не запустилась: " + err.Error())
			}
		}()
	case mac == nil:
		err = errors.New("программа не запущена")
	case w == "add":
		_, err = mac.add(x)
	case w == "rename":
		err = mac.rename(x, y)
	case w == "remove":
		err = mac.remove(x)
	case w == "lan":
		if err = mac.setLAN(x == "1"); x == "1" {
			go askForLAN()
		}
	case w == "stop": // out of the call before the end
		stop()
		select {
		case <-done:
		case <-time.After(4 * time.Second):
		}
	}
	if err != nil {
		out.Error = err.Error()
	}
	out.People = []seenByMac{}
	if mac != nil {
		st := mac.status()
		out.Ready, out.Fail, out.LAN = st.Ready, st.Fail, st.LAN
		for _, v := range st.Seen {
			link, _ := mac.link(v.person)
			out.People = append(out.People, seenByMac{v.Name, v.IP, v.online(), v.Down, v.Up, link})
		}
	}
	raw, _ := json.Marshal(out)
	return C.CString(string(raw))
}

//export homeFree
func homeFree(s *C.char) { C.free(unsafe.Pointer(s)) }

// askForLAN writes a byte into the home network, so that macOS asks its question about it
// while somebody sits at the Mac, and not when a phone first wants the printer.
func askForLAN() {
	all, _ := net.InterfaceAddrs()
	for _, a := range all {
		n, ok := a.(*net.IPNet)
		if !ok || n.IP.To4() == nil || !n.IP.IsPrivate() {
			continue
		}
		ip := n.IP.Mask(n.Mask).To4()
		ip[3]++
		if c, err := net.Dial("udp4", net.JoinHostPort(ip.String(), "9")); err == nil {
			_, _ = c.Write([]byte{0})
			_ = c.Close()
		}
	}
}
