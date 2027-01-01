// SPDX-License-Identifier: MIT

package outside

// "Russian apps past the VPN": an app is not known to us, where it goes is. Services are
// listed by name; everything else Russian is known by the network its address is in, so an
// app that keeps addresses, or asks a DNS of its own, goes past the VPN too.

import (
	_ "embed"
	"fmt"
	"net/netip"
	"sort"
	"strings"
	"sync"

	"gvisor.dev/gvisor/pkg/tcpip"
)

// Russia in the list of names stands for all of that. Names refuses it: it is a switch, not a site.
const Russia = "@russia"

//go:generate python3 ../../tools/russia.py

//go:embed russia-nets.txt
var russiaNets string

//go:embed russia-names.txt
var russiaNames string

// viaVPN go through the VPN even at a Russian address: these keep caches at Russian providers.
const viaVPN = `
googlevideo.com youtube.com youtube-nocookie.com youtu.be ytimg.com ggpht.com googleusercontent.com
google.com google.ru googleapis.com gstatic.com gvt1.com gvt2.com
instagram.com cdninstagram.com facebook.com facebook.net fbcdn.net fbsbx.com threads.net threads.com whatsapp.com whatsapp.net
tiktok.com tiktokv.com tiktokcdn.com ttwstatic.com byteoversea.com ibytedtos.com
twitter.com x.com twimg.com t.co discord.com discord.gg discord.media discordapp.com discordapp.net
telegram.org t.me signal.org netflix.com nflxvideo.net nflximg.net nflxso.net spotify.com scdn.co linkedin.com licdn.com`

type nameSet map[string]bool

func newNameSet(text string) nameSet {
	set := nameSet{}
	for _, line := range strings.Split(text, "\n") {
		line, _, _ = strings.Cut(line, "#")
		for _, n := range strings.Fields(line) {
			set[n] = true
		}
	}
	return set
}

// has says whether name is of the set, or under one that is.
func (s nameSet) has(name string) bool {
	for len(s) > 0 {
		if s[name] {
			return true
		}
		_, up, ok := strings.Cut(name, ".")
		if !ok {
			break
		}
		name = up
	}
	return false
}

// ranges are [first, last] addresses, in order and apart.
type ranges [][2]uint32

func (r ranges) has(a tcpip.Address) bool {
	n := number(a.As4())
	i := sort.Search(len(r), func(i int) bool { return r[i][0] > n })
	return i > 0 && n <= r[i-1][1]
}

func number(a [4]byte) uint32 {
	return uint32(a[0])<<24 | uint32(a[1])<<16 | uint32(a[2])<<8 | uint32(a[3])
}

// russia reads the two files once; it is not called while the switch is off.
var russia = sync.OnceValues(func() (ranges, nameSet) {
	var nets ranges
	for _, line := range strings.Split(strings.TrimSpace(russiaNets), "\n") {
		var ip string
		var n uint32
		if _, err := fmt.Sscan(line, &ip, &n); err != nil {
			panic("russia-nets.txt: " + line)
		}
		first := number(netip.MustParseAddr(ip).As4())
		nets = append(nets, [2]uint32{first, first + n - 1})
	}
	return nets, newNameSet(russiaNames)
})
