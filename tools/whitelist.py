#!/usr/bin/env python3
"""Writes pkg/outside/whitelist.txt: the services that stay open when a mobile operator
lets only its white list through. Run it before a release; needs git, dig and the network.

Every service with a host in github.com/hxehex/russia-mobile-internet-whitelist, which people
collect during the lockdowns, and those of github.com/hydraponique/roscomvpn-geosite whose
addresses are all in the first one's networks. Both MIT; the licences are in the file's head."""
import bisect, ipaddress, pathlib, re, subprocess, tempfile
from concurrent.futures import ThreadPoolExecutor

OUT = pathlib.Path(__file__).resolve().parent.parent / "pkg/outside/whitelist.txt"
SEEN, MORE = "hxehex/russia-mobile-internet-whitelist", "hydraponique/roscomvpn-geosite"


def words(path):
    return [w[0] for w in (line.split("#")[0].split() for line in path.read_text().splitlines()) if w]


def addresses(name):
    out = subprocess.run(["dig", "+short", "+time=2", "+tries=2", "@77.88.8.8", name], capture_output=True, text=True).stdout
    return name, [int(ipaddress.IPv4Address(a)) for a in re.findall(r"^\d+\.\d+\.\d+\.\d+$", out, re.M)]


with tempfile.TemporaryDirectory() as tmp:
    tmp = pathlib.Path(tmp)
    for i, repo in enumerate((SEEN, MORE)):
        subprocess.run(["git", "clone", "-q", "--depth", "1", f"https://github.com/{repo}", tmp / str(i)], check=True)
    hosts = [h.lower() for h in words(tmp / "0/whitelist.txt")]
    nets = sorted((int(n[0]), int(n[-1])) for n in map(ipaddress.ip_network, words(tmp / "0/cidrwhitelist.txt")) if n.version == 4)
    more = {n.rpartition(":")[2].lower() for n in words(tmp / "1/data/whitelist")}
    licences = [(r, (tmp / str(i) / "LICENSE").read_text()) for i, r in enumerate((SEEN, MORE))]

firsts = [a for a, _ in nets]


def is_open(a):
    i = bisect.bisect_right(firsts, a) - 1
    return i >= 0 and a <= nets[i][1]


names = {".".join(h.split(".")[-2:]) for h in hosts}  # a service's other hosts that are closed go through the VPN by themselves
with ThreadPoolExecutor(24) as pool:
    found = dict(pool.map(addresses, more))
names |= {n for n, ips in found.items() if ips and all(map(is_open, ips))}
assert len(names) > 200, "the lists look cut short"
kept = sorted(n for n in names if not any(n.endswith("." + up) for up in names))
head = "".join(f"# {line}".rstrip() + "\n" for repo, text in licences for line in (f"github.com/{repo}", *text.splitlines()))
OUT.write_text(head + "\n".join(kept) + "\n")
print(len(kept), "names")
