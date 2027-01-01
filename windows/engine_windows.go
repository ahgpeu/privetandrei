// SPDX-License-Identifier: MIT

package main

// One connection from the button to the button: TunnelService.kt of the Android app, with
// Windows' own adapter in place of VpnService.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/tailscale/wf"
	"golang.zx2c4.com/wireguard/tun"

	"github.com/cacggghp/vk-turn-proxy/android/bridge"
)

type state struct {
	Running, Connected, Failed, NetworkDown bool
	Status, Detail                          string
	Since                                   time.Time
}

type engine struct {
	dir string
	r   *router

	mu     sync.Mutex
	st     state
	cancel context.CancelFunc
	done   chan struct{}
}

func newEngine(dir string) *engine {
	return &engine{dir: dir, r: newRouter(filepath.Join(dir, "routes.json")), st: state{Status: "Отключено"}}
}

func (e *engine) state() state {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.st
}

func (e *engine) set(f func(*state)) {
	e.mu.Lock()
	f(&e.st)
	e.mu.Unlock()
}

func (e *engine) detail(s string) { e.set(func(st *state) { st.Detail = s }) }

func (e *engine) start(server string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.st.Running {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	e.cancel, e.done = cancel, done
	e.st = state{Running: true, Status: "Подключаемся…", Detail: "Готовим подключение"}
	go func() {
		defer close(done)
		defer cancel()
		var err error
		for again := true; again; {
			again, err = e.session(ctx, server)
		}
		e.set(func(st *state) {
			*st = state{Status: "Отключено"}
			if err != nil && ctx.Err() == nil {
				*st = state{Failed: true, Status: "Не подключилось", Detail: err.Error()}
			}
		})
		if err != nil && ctx.Err() == nil {
			log.Printf("app: %v", err)
		}
	}()
}

// stop returns once the network is as it was, or after 15 s.
func (e *engine) stop() {
	e.mu.Lock()
	cancel, done := e.cancel, e.done
	if e.st.Running {
		e.st.Status, e.st.Detail = "Отключаемся…", ""
	}
	e.mu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		log.Printf("app: still stopping after 15 s")
	}
}

// session runs until ctx ends. again: the call it went through is dead and a fresh one is
// ready, connect once more.
func (e *engine) session(ctx context.Context, server string) (again bool, err error) {
	e.set(func(st *state) {
		*st = state{Running: true, Status: "Подключаемся…", Detail: "Готовим подключение"}
	})
	e.r.start()
	defer e.r.stop()
	backup, err := e.prepareCalls(server)
	if err != nil || ctx.Err() != nil {
		return false, err
	}

	var wall *wf.Session
	defer func() { // after the adapter is gone: nothing slips past in between
		if wall != nil {
			_ = wall.Close()
		}
	}()
	e.detail("Запускаем")
	raw, err := bridge.Start(backup, server, e.dir, "")
	if err != nil {
		return false, err
	}
	defer bridge.Stop()
	defer context.AfterFunc(ctx, bridge.Stop)() // frees the waits below at once
	var started struct{ Mode string }
	_ = json.Unmarshal([]byte(raw), &started)

	wctx, unwatch := context.WithCancel(ctx)
	var watching sync.WaitGroup
	watching.Go(func() {
		e.r.watch(wctx, func(up bool) {
			e.set(func(st *state) { st.NetworkDown = !up })
			bridge.NetworkChanged(up)
		}, bridge.WakeHealthCheck)
	})
	defer watching.Wait()
	defer unwatch()

	for waited := 0; ; {
		ready, err := bridge.WaitReady(15_000)
		if err != nil || ctx.Err() != nil {
			return false, err
		}
		if ready {
			break
		}
		waited += 15
		e.detail(fmt.Sprintf("Ждём первое соединение · %d с", waited))
	}
	if started.Mode == "SRTP-WRAP-A" {
		e.detail("Получаем настройки от сервера")
	}
	raw, err = bridge.Provision(30_000)
	if err != nil || ctx.Err() != nil {
		return false, err
	}
	var cfg struct {
		Address netip.Prefix
		DNS     []netip.Addr
		MTU     int
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return false, err
	}

	e.detail("Настраиваем Windows")
	dev, luid, err := openAdapter(cfg.Address, cfg.DNS, cfg.MTU)
	if err != nil {
		return false, fmt.Errorf("сетевой адаптер не создан: %w", err)
	}
	e.r.setTunnel(uint64(luid))
	log.Printf("app: adapter ready, address %s, DNS %v, MTU %d", cfg.Address, cfg.DNS, cfg.MTU)
	if err := bridge.AttachDevice(func() (tun.Device, error) { return dev, nil }); err != nil {
		_ = dev.Close() // harmless when the core has closed it already
		return false, err
	}
	if wall, err = guard(luid); err != nil {
		return false, fmt.Errorf("защита от утечек не включилась: %w", err)
	}
	log.Printf("app: leak protection is on")
	if err := routeAll(luid); err != nil {
		return false, fmt.Errorf("маршруты не настроились: %w", err)
	}
	e.set(func(st *state) {
		st.Connected, st.Status, st.Detail, st.Since = true, "Подключено", "", time.Now()
	})
	log.Printf("app: connected, the internet goes through the tunnel")
	return e.watchCall(ctx, server, firstCall(backup)), nil
}

// watchCall: no connection through VK for 90 s with the network there. When the call itself is
// dead, it is time to reconnect through a fresh one (true).
func (e *engine) watchCall(ctx context.Context, server, call string) bool {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for idle := 0; ; {
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
		}
		if c := stats(); e.state().NetworkDown || c.Active > c.DION {
			idle = 0
			continue
		}
		if idle++; idle < 6 {
			continue
		}
		idle = 0
		backup, err := e.prepareCalls(server)
		if err == nil && ctx.Err() == nil && firstCall(backup) != call {
			return true
		}
	}
}

type counters struct {
	Active int   `json:"active_conns"`
	DION   int   `json:"dion_conns"` // of Active
	Tx     int64 `json:"tx_bytes"`
	Rx     int64 `json:"rx_bytes"`
}

func stats() (c counters) {
	_ = json.Unmarshal([]byte(bridge.Stats()), &c)
	return c
}

// The servers and calls, in the format of the phones' backup.

var storeMu sync.Mutex

func (e *engine) store() string { return filepath.Join(e.dir, "backup.json") }

func (e *engine) load() (string, error) {
	raw, err := os.ReadFile(e.store())
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return string(raw), err
}

func (e *engine) save(backup string) error {
	tmp := e.store() + ".new"
	if err := os.WriteFile(tmp, []byte(backup), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, e.store())
}

// edit applies one of the bridge's {"backup","summary"} calls to the store.
func (e *engine) edit(f func(backup string) (string, error)) (summary string, err error) {
	storeMu.Lock()
	defer storeMu.Unlock()
	old, err := e.load()
	if err != nil {
		return "", err
	}
	raw, err := f(old)
	if err != nil {
		return "", err
	}
	var out struct{ Backup, Summary string }
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return "", err
	}
	return out.Summary, e.save(out.Backup)
}

// prepareCalls takes seconds: the store is not held meanwhile, and an edit made then wins.
func (e *engine) prepareCalls(server string) (string, error) {
	old, err := e.load()
	if err != nil {
		return "", err
	}
	raw, err := bridge.PrepareCalls(old, server, e.dir)
	if err != nil {
		return "", err
	}
	var out struct{ Backup string }
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return "", err
	}
	storeMu.Lock()
	defer storeMu.Unlock()
	if now, err := e.load(); err == nil && now == old && out.Backup != old {
		if err := e.save(out.Backup); err != nil {
			log.Printf("app: the calls are not kept: %v", err)
		}
	}
	return out.Backup, nil
}

func (e *engine) servers() (names []string) {
	backup, err := e.load()
	if err != nil || backup == "" {
		return nil
	}
	raw, err := bridge.Servers(backup)
	if err != nil {
		log.Printf("app: %v", err)
		return nil
	}
	var list []struct{ Name string }
	_ = json.Unmarshal([]byte(raw), &list)
	for _, s := range list {
		names = append(names, s.Name)
	}
	return names
}

// ways: the two switches, Room is false when the server has no DION, and the server's connections over each.
type ways struct {
	VK, DION           bool
	Room               bool
	VKConns, DIONConns int
}

func (e *engine) transports(server string) (w ways) {
	backup, _ := e.load()
	raw, err := bridge.Transports(backup, server, e.dir)
	if err != nil {
		log.Printf("app: %v", err)
	}
	_ = json.Unmarshal([]byte(raw), &w)
	return w
}

func firstCall(backup string) string {
	var b struct {
		Settings struct {
			VKLink string `json:"vkLink"`
		} `json:"settings"`
	}
	_ = json.Unmarshal([]byte(backup), &b)
	first, _, _ := strings.Cut(b.Settings.VKLink, "\n")
	return first
}
