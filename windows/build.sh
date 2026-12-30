#!/bin/sh
# Builds build/privetandrei.exe on any system: ./build.sh [version]
set -eu
cd "$(dirname "$0")"
mkdir -p build
# WireGuard's signed driver library; the sum is the one wintun.net shows.
if ! [ -f wintun.dll ]; then
  curl -fsS -o build/wintun.zip https://www.wintun.net/builds/wintun-0.14.1.zip
  echo "07c256185d6ee3652e09fa55c0b673e2624b565e02c4b9091c79ca7d2f24ef51  build/wintun.zip" | sha256sum -c -
  dll=wintun/bin/amd64/wintun.dll
  # Windows has no unzip, but its own tar reads zip
  { unzip -p build/wintun.zip $dll || "$SYSTEMROOT/System32/tar.exe" -xOf build/wintun.zip $dll; } > build/wintun.dll
  mv build/wintun.dll wintun.dll
fi
go run github.com/tc-hib/go-winres@v0.3.3 simply --arch amd64 --admin --manifest gui \
  --icon ../ios/App/Assets.xcassets/AppIcon.appiconset/icon_1024.png \
  --product-name privet@ndrei --file-description privet@ndrei --original-filename privetandrei.exe
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath \
  -ldflags "-s -w -H windowsgui -X main.version=${1:-dev}" -o build/privetandrei.exe .
ls -l build/privetandrei.exe
