package proxy

import (
	"bytes"
	"encoding/binary"
	"os"
	"testing"
	"time"

	"golang.zx2c4.com/wireguard/tun"
)

// systemTUN is a TUN whose system always has a packet to send.
type systemTUN struct {
	tun.Device
	got [][]byte
}

func (f *systemTUN) Read(bufs [][]byte, sizes []int, offset int) (int, error) {
	pkt := make([]byte, 40)
	pkt[0] = 0x45
	copy(pkt[12:], []byte{10, 66, 66, 7})
	sizes[0] = copy(bufs[0][offset:], pkt)
	return 1, nil
}

func (f *systemTUN) Write(bufs [][]byte, offset int) (int, error) {
	for _, b := range bufs {
		f.got = append(f.got, append([]byte(nil), b[offset:]...))
	}
	return len(bufs), nil
}

const roomA, roomB = "https://dion.vc/event/a", "https://dion.vc/event/b"

// question reads the tunnel's device until the question comes out of it.
func question(t *testing.T, d tun.Device) []byte {
	t.Helper()
	buf, sizes := [][]byte{make([]byte, 2000)}, []int{0}
	for range 3 {
		if _, err := d.Read(buf, sizes, 16); err != nil {
			t.Fatal(err)
		}
		if q := buf[0][16 : 16+sizes[0]]; bytes.Contains(q, []byte("privet-room?")) {
			return append([]byte(nil), q...)
		}
	}
	return nil
}

// answerTo is what the server (server/core/server/room.go) sends back, as the TUN is given it.
func answerTo(q []byte, link string) []byte {
	a := append([]byte(nil), q[:28]...)
	copy(a[12:16], q[16:20])
	copy(a[16:20], q[12:16])
	a = append(append(append(a, "privet-room!"...), q[40:48]...), link...)
	binary.BigEndian.PutUint16(a[2:], uint16(len(a)))
	return append(make([]byte, 16), a...)
}

func TestServerNamesTheRoom(t *testing.T) {
	dir := t.TempDir()
	const peer = "127.0.0.1:9"
	start := func(given string) (*Proxy, *systemTUN, tun.Device) {
		p := dionTestProxy(t, Config{VKLink: "https://vk.ru/call/join/x", DIONLink: given, DIONRoomDir: dir, UseSrtp: true, NumConns: 2})
		f := &systemTUN{}
		return p, f, p.WrapTUN(f)
	}
	room := func(p *Proxy) string {
		if s := p.side.Load(); s != nil {
			return s.config.DIONLink
		}
		return ""
	}
	wait := func(p *Proxy, want string) {
		t.Helper()
		for i := 0; room(p) != want; i++ {
			if i == 300 {
				t.Fatalf("room %q, want %q", room(p), want)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	p, f, d := start("")
	if room(p) != "" || question(t, d) != nil {
		t.Fatal("a room, or a question, before there is a way to the server")
	}
	p.activeConns.Add(1)
	q := question(t, d)
	if len(q) != 48 || !bytes.Equal(q[12:20], []byte{10, 66, 66, 7, 10, 66, 66, 1}) || binary.BigEndian.Uint16(q[22:]) != 56001 {
		t.Fatalf("the question: %x", q)
	}
	sum := uint32(0)
	for i := 0; i < 20; i += 2 {
		sum += uint32(binary.BigEndian.Uint16(q[i:]))
	}
	if sum>>16+sum&0xffff != 0xffff {
		t.Error("the question's checksum is wrong: the server's system drops it")
	}
	if question(t, d) != nil {
		t.Error("asked again at once")
	}
	forged := answerTo(q, roomB)
	forged[16+40]++
	other := append(make([]byte, 16), q...) // any packet of the user's
	if n, err := d.Write([][]byte{forged, other, answerTo(q, roomA), other}, 16); n != 4 || err != nil || len(f.got) != 3 {
		t.Fatalf("wrote %d, %v, the system got %d", n, err, len(f.got))
	}
	wait(p, roomA)

	// Kept: the next start has it at once, and an unanswered question takes nothing away.
	p, _, d = start("")
	if room(p) != roomA {
		t.Fatal("the room was not kept")
	}
	d.(*roomTUN).silent()
	// VK is not needed any more.
	if alone := dionTestProxy(t, Config{DIONRoomDir: dir, UseSrtp: true}); !alone.config.dion || alone.config.DIONLink != roomA {
		t.Error("DION does not start alone")
	}
	// A new settings link to the same server goes before it, and the server's next word before that.
	p, _, d = start(roomB)
	if room(p) != roomB {
		t.Fatal("the new settings link's room was not taken")
	}
	p.activeConns.Add(1)
	_, _ = d.Write([][]byte{answerTo(question(t, d), roomA+"/")}, 16)
	wait(p, roomA)
	if p, _, _ = start(roomB); room(p) != roomA {
		t.Error("an old settings link outranks the server")
	}

	// The server has none any more.
	p, _, d = start(roomB)
	p.activeConns.Add(1)
	_, _ = d.Write([][]byte{answerTo(question(t, d), "")}, 16)
	wait(p, "")
	for i := 0; ; i++ {
		if link, said := ServersDIONRoom(dir, peer, roomB); said && link == "" {
			break
		} else if i == 300 {
			t.Fatal("the server's refusal was not kept")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if link, said := ServersDIONRoom(dir, "another:1", ""); link != "" || said {
		t.Error("another server's word was taken")
	}
	if st, err := os.Stat(dir + "/dion-rooms.json"); err != nil || st.Mode().Perm() != 0o600 {
		t.Error("the rooms are for the app alone:", err)
	}
}
