#!/bin/sh
# Builds ../build/privetandrei-home.app on a Mac with Xcode: mac/build.sh [version] [signing identity]
# Without an identity the program runs on this Mac only.
set -eu
cd "$(dirname "$0")/.."
A=build/privetandrei-home.app/Contents
rm -rf build/privetandrei-home.app build/mac && mkdir -p $A/MacOS $A/Resources build/mac/icon.iconset
export MACOSX_DEPLOYMENT_TARGET=14.0
for arch in arm64 amd64; do
  clang=arm64; [ $arch = arm64 ] || clang=x86_64
  CGO_ENABLED=1 GOARCH=$arch CGO_CFLAGS="-arch $clang" CGO_LDFLAGS="-arch $clang" go build -buildmode=c-archive -trimpath \
    -ldflags "-s -w -X main.version=${1:-dev}" -o build/mac/$arch.a .
  swiftc -O -swift-version 5 -parse-as-library -target $clang-apple-macos14.0 -import-objc-header mac/home.h \
    mac/*.swift ../ios/App/Look.swift build/mac/$arch.a -lresolv -framework CoreFoundation -framework Security -o build/mac/$clang
done
lipo -create build/mac/arm64 build/mac/x86_64 -output $A/MacOS/home
for s in 16 32 128 256 512; do
  for x in 1 2; do
    n=icon_${s}x$s; [ $x = 1 ] || n=$n@2x
    sips -z $((s * x)) $((s * x)) ../ios/App/Assets.xcassets/AppIcon.appiconset/icon_1024.png --out build/mac/icon.iconset/$n.png >/dev/null
  done
done
iconutil -c icns build/mac/icon.iconset -o $A/Resources/icon.icns
cp mac/Info.plist $A/Info.plist
plutil -replace CFBundleShortVersionString -string "${1:-dev}" $A/Info.plist
codesign --force --options runtime --sign "${2:--}" build/privetandrei-home.app
