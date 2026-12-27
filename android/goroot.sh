#!/bin/sh
# Prints the path of a copy of Go whose clock runs while the phone sleeps.
# Go's timers stand on CLOCK_MONOTONIC, which Android stops in deep sleep: the
# core's pings and lease refreshes came late by the whole sleep, and the core
# could not see that it had slept. CLOCK_BOOTTIME is what the WireGuard app for
# Android and this project's iPhone build (WireGuardBridge/Makefile) use.
set -eu
real=$(go env GOROOT)
out=$(cd "$(dirname "$0")" && pwd)/build/goroot-$(go env GOVERSION)
if [ ! -f "$out/.patched" ]; then
	rm -rf "$out"
	mkdir -p "$out"
	cp -R "$real/." "$out/"
	chmod -R u+w "$out"
	echo 'module goroot' > "$out/../go.mod" # keeps the copy out of the modules around it
	cd "$out/src/runtime"
	sed -i.orig -E 's/^(#define CLOCK_MONOTONIC[[:space:]]+)1$/\17/' sys_linux_arm64.s sys_linux_arm.s
	sed -i.orig -E 's,(MOVL[[:space:]]+\$)1(\, [^/]*// CLOCK_MONOTONIC),\17\2,' sys_linux_amd64.s time_linux_amd64.s
	for f in sys_linux_arm64.s sys_linux_arm.s sys_linux_amd64.s time_linux_amd64.s; do
		if cmp -s $f $f.orig; then echo "goroot.sh: the clock is not where it was in $real/src/runtime/$f" >&2; exit 1; fi
		rm $f.orig
	done
	touch "$out/.patched"
fi
echo "$out"
