// SPDX-License-Identifier: MIT

//go:build !linux

package bridge

import (
	"errors"

	"golang.zx2c4.com/wireguard/tun"
)

// openTUN is Android's alone: on iOS the tunnel runs in WireGuardBridge
// (wgAttachWireGuard), and this package only prepares what it starts with.
func openTUN(int) (tun.Device, error) { return nil, errors.New("Attach: Android only") }
