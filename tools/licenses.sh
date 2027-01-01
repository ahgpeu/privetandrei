#!/bin/sh
# Writes THIRD_PARTY_LICENSES.txt: the licences of the libraries inside the
# server and the apps, which ask to be shipped with them. Run after changing a
# dependency; the GitHub build checks that the file is current.
set -e
cd "$(dirname "$0")/.."
modules() { go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}	{{.Dir}}{{end}}{{end}}' "$@"; }
{
	echo "Библиотеки внутри программ privet@ndrei и их лицензии."
	{ (cd server/core && GOOS=linux modules ./cmd/server); (cd android/bridge && GOOS=android GOARCH=arm64 CGO_ENABLED=1 modules .)
		(cd WireGuardBridge && GOOS=ios GOARCH=arm64 CGO_ENABLED=1 modules -tags ios .)
		(cd windows && GOOS=windows CGO_ENABLED=0 modules -e .); } | # -e: wintun.dll is there only after build.sh
		sort -u -k1,1 | grep -v "^github.com/cacggghp/vk-turn-proxy" | while IFS='	' read -r path dir; do
		printf '\n===== %s\n\n' "$path"
		if [ "$path" = github.com/bogdanfinn/fhttp ]; then
			echo "Derived from the Go standard library (net/http), under the licence of Go: see the end of this file."
		else
			find "$dir" -maxdepth 1 -type f -name "LICENSE*" -exec cat {} +
		fi
	done
	printf '\n===== AndroidX, Material Components for Android, Kotlin, ZXing, ZXing Android Embedded (Android app)\n\nApache License 2.0, the same text as under github.com/cbeuw/connutil.\n'
	printf '\n===== Wintun, the network driver (Windows app)\n\n'
	cat windows/wintun-LICENSE.txt
	printf '\n===== Names of Russian services: v2fly/domain-list-community\n\n'
	sed -n '2,/^[^#]/{s/^# \{0,1\}//p}' pkg/outside/russia-names.txt
	printf '\n===== Go: runtime and standard library\n\n'
	cat "$(go env GOROOT)/LICENSE"
} > THIRD_PARTY_LICENSES.txt
