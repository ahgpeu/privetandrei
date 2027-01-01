#!/usr/bin/env python3
"""Writes pkg/outside/russia-nets.txt and russia-names.txt: what the switch
"Russian apps past the VPN" knows. Run it before a release; needs git and the network.

The networks are RIPE NCC's own statistics (country RU), the names are from
https://github.com/v2fly/domain-list-community (MIT, in the file's head)."""
import ipaddress, pathlib, subprocess, tempfile, urllib.request

# Services people use, and not whole zones: an unlisted .ru site is known by its network.
LISTS = """category-bank-ru category-gov-ru category-ecommerce-ru category-retail-ru category-travel-ru
category-medicine-ru category-entertainment-ru category-education-ru sber tbank-ru ozon wildberries yandex
vk mailru-group avito mts-ru t2-ru headhunter cdek gismeteo kontur""".split()
OUT = pathlib.Path(__file__).resolve().parent.parent / "pkg/outside"

with urllib.request.urlopen("https://ftp.ripe.net/pub/stats/ripencc/delegated-ripencc-latest", timeout=60) as r:
    rows = [line.split("|") for line in r.read().decode().splitlines()]
ranges = []
for start, count in sorted((int(ipaddress.ip_address(r[3])), int(r[4])) for r in rows if len(r) > 6 and r[1] == "RU" and r[2] == "ipv4"):
    if ranges and ranges[-1][0] + ranges[-1][1] == start:
        ranges[-1][1] += count
    else:
        ranges.append([start, count])
assert len(ranges) > 5000, "the statistics look cut short"

with tempfile.TemporaryDirectory() as tmp:
    subprocess.run(["git", "clone", "-q", "--depth", "1", "https://github.com/v2fly/domain-list-community", tmp], check=True)
    data, seen, names = pathlib.Path(tmp, "data"), set(), set()

    def load(name):
        if name in seen:
            return
        seen.add(name)
        for line in (data / name).read_text().splitlines():
            word = line.split("#")[0].split()[:1]
            if not word:
                continue
            kind, _, rest = word[0].rpartition(":")
            if kind == "include":
                load(rest)
            elif kind in ("", "domain", "full"):
                names.add(rest.lower())

    for name in LISTS:
        load(name)
    licence = pathlib.Path(tmp, "LICENSE").read_text()

(OUT / "russia-nets.txt").write_text("".join(f"{ipaddress.ip_address(a)} {n}\n" for a, n in ranges))
parents = lambda n: {n.split(".", i)[i] for i in range(1, n.count(".") + 1)}
kept = sorted(n for n in names if not parents(n) & names)
(OUT / "russia-names.txt").write_text("".join(f"# {l}".rstrip() + "\n" for l in ("github.com/v2fly/domain-list-community", *licence.splitlines())) + "\n".join(kept) + "\n")
print(len(ranges), "networks,", len(kept), "names")
