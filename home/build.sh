#!/bin/sh
# Builds build/privetandrei-home.exe on any system: ./build.sh [version]
set -eu
cd "$(dirname "$0")"
mkdir -p build
go run github.com/tc-hib/go-winres@v0.3.3 simply --arch amd64 --manifest gui \
  --icon ../ios/App/Assets.xcassets/AppIcon.appiconset/icon_1024.png \
  --product-name "privet@ndrei home" --file-description "privet@ndrei home" --original-filename privetandrei-home.exe
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath \
  -ldflags "-s -w -H windowsgui -X main.version=${1:-dev}" -o build/privetandrei-home.exe .
ls -l build/privetandrei-home.exe
