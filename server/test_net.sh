#!/bin/sh
# debian/net on a stand of network namespaces: two clients reach the internet, not
# each other, unless the owner allows it.   sudo sh server/test_net.sh
set -e
cd "$(dirname "$0")"
srv=pnet-srv; a=pnet-a; b=pnet-b; www=pnet-www
clean() { for n in $srv $a $b $www; do ip netns del $n 2>/dev/null || true; done; }
PRIVET_ETC=$(mktemp -d); export PRIVET_ETC
trap 'clean; rm -rf "$PRIVET_ETC"' EXIT; clean
for n in $srv $a $b $www; do ip netns add $n; done
in_() { ns=$1; shift; ip netns exec "$ns" "$@"; }

# One interface for both clients, as WireGuard's; /32 sends all through the server
in_ $srv ip link add privet0 type bridge
in_ $srv ip addr add 10.66.66.1/24 dev privet0
in_ $srv ip link set privet0 up
i=2
for n in $a $b; do
	in_ $srv ip link add p$i type veth peer name eth0 netns $n
	in_ $srv ip link set p$i master privet0 up
	in_ $n ip addr add 10.66.66.$i/32 dev eth0
	in_ $n ip link set eth0 up
	in_ $n ip route add 10.66.66.1 dev eth0
	in_ $n ip route add default via 10.66.66.1
	i=$((i + 1))
done
in_ $srv ip link add wan type veth peer name eth0 netns $www
in_ $srv ip addr add 203.0.113.1/24 dev wan
in_ $srv ip link set wan up
in_ $www ip addr add 203.0.113.9/24 dev eth0
in_ $www ip link set eth0 up

sees() { in_ "$1" ping -c1 -W2 "$2" >/dev/null 2>&1; }
fail() { echo "FAIL: $1"; exit 1; }
in_ $srv sysctl -qw net.ipv4.ip_forward=1 net.ipv4.conf.all.send_redirects=0 net.ipv4.conf.privet0.send_redirects=0
sees $a 10.66.66.3 || fail "the stand: clients must see each other without the rules"
in_ $srv sh debian/net up privet0
! sees $a 10.66.66.3 || fail "client a sees client b"
! sees $b 10.66.66.2 || fail "client b sees client a"
sees $a 203.0.113.9 && sees $b 203.0.113.9 || fail "no internet" # no route back: only with NAT
sees $a 10.66.66.1 || fail "the server itself does not answer"
touch "$PRIVET_ETC/lan"
in_ $srv sh debian/net down privet0; in_ $srv sh debian/net up privet0
sees $a 10.66.66.3 && sees $b 10.66.66.2 || fail "allowed to see each other, but do not"
sees $a 203.0.113.9 || fail "no internet with the clients' network on"
in_ $srv sh debian/net down privet0
echo ok
