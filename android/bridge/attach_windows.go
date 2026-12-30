// SPDX-License-Identifier: MIT

package bridge

import "golang.zx2c4.com/wireguard/tun"

// AttachDevice is Attach for the Windows app, which makes the adapter itself.
// open is called once the core is known to be ready for it.
func AttachDevice(open func() (tun.Device, error)) error { return attach(open) }
