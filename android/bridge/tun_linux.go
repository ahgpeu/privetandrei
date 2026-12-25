// SPDX-License-Identifier: MIT

package bridge

import "golang.zx2c4.com/wireguard/tun"

// openTUN wraps the descriptor VpnService handed over.
func openTUN(fd int) (tun.Device, error) {
	d, _, err := tun.CreateUnmonitoredTUNFromFD(fd)
	return d, err
}
