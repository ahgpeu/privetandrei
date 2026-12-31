package proxy

// The DION room of the second transport (dion.go) is the server owner's, and
// the server keeps it. It tells it inside the VPN, where only a client whose
// WireGuard key it knows can ask: a datagram to the server's own address there
// (server/core/server/room.go). The app's sockets go past its own VPN, so the
// question is slipped among the packets WireGuard reads from the TUN and the
// answer is taken out of those it writes.
//
// The answer is kept on the device and used at every start, so that DION works
// without VK, until the server says otherwise or the user is given a new
// settings link to it with another room. No answer (an old server, a broken
// connection) changes nothing.

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"golang.zx2c4.com/wireguard/tun"
)

const (
	roomPort   = 56001
	roomAsk    = "privet-room?" // then 8 bytes of ours
	roomAnswer = "privet-room!" // then the same 8 bytes and the room's link; no link = no DION there
	roomEvery  = 3 * time.Second
	roomTries  = 20
)

var roomFileMu sync.Mutex

type keptRoom struct {
	Room  string `json:"room"`  // "" = the server said it has none
	Given string `json:"given"` // the settings link's room when the server said it
}

func readRooms(dir string) map[string]keptRoom {
	rooms := map[string]keptRoom{}
	if raw, err := os.ReadFile(filepath.Join(dir, "dion-rooms.json")); err == nil {
		_ = json.Unmarshal(raw, &rooms)
	}
	return rooms
}

// ServersDIONRoom is the room to use with the server at peer (host:port):
// what it said itself, or given, the settings link's, when that is newer or
// the server has said nothing yet. said with an empty link: there is no DION.
func ServersDIONRoom(dir, peer, given string) (link string, said bool) {
	if dir != "" {
		roomFileMu.Lock()
		defer roomFileMu.Unlock()
		if kept, ok := readRooms(dir)[peer]; ok && (given == "" || given == kept.Given) {
			return kept.Room, true
		}
	}
	return given, false
}

func keepDIONRoom(dir, peer string, room keptRoom) {
	roomFileMu.Lock()
	defer roomFileMu.Unlock()
	rooms := readRooms(dir)
	if was, ok := rooms[peer]; ok && was == room {
		return
	}
	rooms[peer] = room
	raw, _ := json.Marshal(rooms)
	path := filepath.Join(dir, "dion-rooms.json")
	err := os.WriteFile(path+".new", raw, 0o600)
	if err == nil {
		err = os.Rename(path+".new", path) // the app reads it while the tunnel writes
	}
	if err != nil {
		log.Printf("dion: the room is not kept for the next start: %v", err)
	}
}

// roomIs takes the server's word: the transport starts, moves to another room
// or stops. When the tunnel itself runs on DION (VK is off) it stays as it is
// until the next start.
func (p *Proxy) roomIs(link string) {
	if link != "" {
		room, err := DIONRoom(link)
		if err != nil {
			log.Printf("dion: the server's room is not a DION link — not used")
			return
		}
		link = "https://dion.vc/event/" + room
	}
	keepDIONRoom(p.config.DIONRoomDir, p.config.PeerAddr, keptRoom{link, p.config.dionGiven})
	if p.config.dion {
		return
	}
	p.sideMu.Lock()
	defer p.sideMu.Unlock()
	if p.ctx.Err() != nil || link == p.sideRoom {
		return
	}
	log.Printf("dion: the server says: room=%v (was %v)", link != "", p.sideRoom != "")
	if s := p.side.Swap(nil); s != nil {
		s.Stop()
	}
	p.sideRoom = link
	if link != "" {
		cfg := p.config
		cfg.DIONLink = link
		go p.addDION(cfg).Start()
	}
}

// WrapTUN is the tunnel's device with the question about the room in it, and
// the uplink timed (WrapTUNForStats).
func (p *Proxy) WrapTUN(d tun.Device) tun.Device {
	d = WrapTUNForStats(d)
	if p.config.DIONRoomDir == "" || !p.config.UseSrtp {
		return d
	}
	t := &roomTUN{Device: d, answer: func(link string) { go p.roomIs(link) }, up: func() bool { return p.GetStats().ActiveConns > 0 }}
	t.silent = func() {
		if p.config.DIONLink == "" { // an old server without a room
			go p.roomIs("")
		}
	}
	_, _ = rand.Read(t.nonce[:])
	return t
}

type roomTUN struct {
	tun.Device
	nonce  [8]byte
	done   atomic.Bool
	answer func(link string)
	silent func()      // nobody answered roomTries questions
	up     func() bool // there is a way to the server

	// Read's own, and Read is one goroutine's.
	src   [4]byte // the tunnel's address, from what the system sends
	tries int
	last  time.Time
}

func (t *roomTUN) Read(bufs [][]byte, sizes []int, offset int) (int, error) {
	if !t.done.Load() && t.src != [4]byte{} && time.Since(t.last) >= roomEvery && t.up() {
		if t.tries == roomTries {
			t.done.Store(true)
			t.silent()
		} else {
			t.tries, t.last = t.tries+1, time.Now()
			sizes[0] = copy(bufs[0][offset:], t.question())
			return 1, nil
		}
	}
	n, err := t.Device.Read(bufs, sizes, offset)
	if n > 0 && !t.done.Load() {
		if pkt := bufs[0][offset : offset+sizes[0]]; len(pkt) >= 20 && pkt[0]>>4 == 4 {
			copy(t.src[:], pkt[12:16])
		}
	}
	return n, err
}

// question is the datagram to the first address of the tunnel's /24, the
// server's in every network it makes.
func (t *roomTUN) question() []byte {
	size := 20 + 8 + len(roomAsk) + 8
	b := make([]byte, size)
	b[0], b[8], b[9] = 0x45, 64, 17
	binary.BigEndian.PutUint16(b[2:], uint16(size))
	copy(b[12:], t.src[:])
	copy(b[16:], []byte{t.src[0], t.src[1], t.src[2], 1})
	sum := uint32(0)
	for i := 0; i < 20; i += 2 {
		sum += uint32(binary.BigEndian.Uint16(b[i:]))
	}
	for sum > 0xffff {
		sum = sum>>16 + sum&0xffff
	}
	binary.BigEndian.PutUint16(b[10:], ^uint16(sum))
	binary.BigEndian.PutUint16(b[20:], roomPort)
	binary.BigEndian.PutUint16(b[22:], roomPort)
	binary.BigEndian.PutUint16(b[24:], uint16(size-20)) // no UDP checksum: IPv4 allows it, WireGuard seals the packet
	copy(b[28:], roomAsk)
	copy(b[28+len(roomAsk):], t.nonce[:])
	return b
}

func (t *roomTUN) Write(bufs [][]byte, offset int) (int, error) {
	for i, b := range bufs {
		link, ok := t.isAnswer(b[offset:])
		if !ok {
			continue
		}
		if !t.done.Swap(true) {
			t.answer(link)
		}
		rest := append(append([][]byte(nil), bufs[:i]...), bufs[i+1:]...) // the system asked nothing
		if len(rest) == 0 {
			return 1, nil
		}
		n, err := t.Write(rest, offset)
		return n + 1, err
	}
	return t.Device.Write(bufs, offset)
}

func (t *roomTUN) isAnswer(pkt []byte) (link string, ok bool) {
	const head = 28 + len(roomAnswer) + 8
	if len(pkt) < head || pkt[0] != 0x45 || pkt[9] != 17 || binary.BigEndian.Uint16(pkt[20:]) != roomPort ||
		!bytes.Equal(pkt[28:28+len(roomAnswer)], []byte(roomAnswer)) || !bytes.Equal(pkt[28+len(roomAnswer):head], t.nonce[:]) {
		return "", false
	}
	return string(pkt[head:]), true
}
