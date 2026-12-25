#!/usr/bin/env bash
# The app's logic (Core, Store, Tunnel) on Linux, without a Mac: the real Swift
# and Go code against a simulated VPN (stub.swift). The screens are not covered.
#   ./ios/check/run.sh      needs go and docker (image swift:6.1)
set -euo pipefail
cd "$(dirname "$0")/../.."
out=$(mktemp -d); trap 'rm -rf "$out"' EXIT
(cd WireGuardBridge && CGO_CFLAGS="-I$PWD/../ios/check" go build -buildmode=c-archive -o "$out/core.a" .)
cp ios/check/*.swift "$out"
grep -v '^import NetworkExtension' ios/App/Tunnel.swift | sed 's/if #available(iOS 16.4, \*) {/if true {/' > "$out/Tunnel.swift"
sed -e 's/\[.atomic, .completeFileProtectionUntilFirstUserAuthentication\]/[.atomic]/' -e '/noBackup/d' -e 's/var dir = /let dir = /' ios/App/Store.swift > "$out/Store.swift"
sed 's/try await Task.detached { .* }.value/try await fakePrepare(backup)/' ios/App/Core.swift > "$out/Core.swift"
grep -q fakePrepare "$out/Core.swift"
docker run --rm -v "$PWD":/r:ro -v "$out":/s:ro swift:6.1 bash -c '
set -e
for f in /r/ios/App/*.swift; do swiftc -frontend -parse "$f"; done
swiftc -swift-version 5 -suppress-warnings -import-objc-header /r/ios/App/BridgeHeader.h -I /r/WireGuardBridge/include \
  -Xcc -I/r/WireGuardBridge/include /s/*.swift /s/core.a -lresolv -o /tmp/run
timeout 90 stdbuf -oL /tmp/run 2>/dev/null'
