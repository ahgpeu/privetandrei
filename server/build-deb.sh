#!/bin/sh
# The server as a Debian package.   ./server/build-deb.sh VERSION [amd64|arm64]
# Needs go and dpkg-deb. Writes server/build/privetandrei-server_ARCH.deb
set -e; umask 022
cd "$(dirname "$0")"
version=${1:?version, for example 1.0}; arch=${2:-amd64}
root=build/$arch; rm -rf "$root"; mkdir -p "$root/DEBIAN"
(cd core && CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -buildvcs=false -trimpath -ldflags "-s -w" -o "../$root/usr/lib/privetandrei/server" ./cmd/server)
install -Dm755 privet.py "$root/usr/bin/privet"
install -Dm755 debian/net "$root/usr/lib/privetandrei/net"
install -Dm644 -t "$root/usr/lib/systemd/system" debian/*.service
install -Dm644 debian/nat.conf "$root/usr/lib/systemd/system/wg-quick@privet0.service.d/nat.conf"
install -Dm644 -t "$root/usr/share/doc/privetandrei-server" README.md ../NOTICE ../CHANGES.md ../THIRD_PARTY_LICENSES.txt
install -Dm644 core/LICENSE "$root/usr/share/doc/privetandrei-server/copyright"
install -m755 debian/preinst debian/postinst debian/prerm debian/postrm "$root/DEBIAN/"
cat > "$root/DEBIAN/control" <<EOF
Package: privetandrei-server
Version: $version
Architecture: $arch
Maintainer: privetandrei <privetandrei@localhost>
Section: net
Priority: optional
Depends: python3 (>= 3.9), wireguard-tools, nftables, iproute2, procps, qrencode
Description: privet@ndrei server: WireGuard behind a DTLS-SRTP listener
 Sets up with "sudo privet setup"; the clients are managed with the same
 command or with a Telegram bot. Based on vk-turn-proxy, GPL-3.0.
EOF
dpkg-deb --root-owner-group -Zxz --build "$root" "build/privetandrei-server_$arch.deb"
