import base64
import email
import json
import os
import shutil
import stat
import subprocess
import sys
import tempfile
import unittest

CONF = """[Interface]
Address = 10.66.66.1/24
ListenPort = 51820
PrivateKey = SERVERPRIV

[Peer]
PublicKey = AAA=
AllowedIPs = 10.66.66.2/32
Endpoint = 127.0.0.1:60368

# Petya
[Peer]
PublicKey = BBB=
PresharedKey = PSKB=
AllowedIPs = 10.66.66.21/32

# Ноутбук
[Peer]
PublicKey = CCC=
PresharedKey = PSKC=
AllowedIPs = 10.66.66.23/32
"""

# A stand-in for wg(8): keys are fake but stable, "set" is recorded in a file.
FAKE_WG = r'''#!/usr/bin/env python3
import sys, os, random, string
a = sys.argv[1:]
log = os.environ["FAKE_WG_LOG"]
if a[0] == "genkey": print("PRIV" + "".join(random.choice(string.ascii_letters) for _ in range(8)) + "=")
elif a[0] == "genpsk": print("PSK" + "".join(random.choice(string.ascii_letters) for _ in range(8)) + "=")
elif a[0] == "pubkey": print("PUB" + sys.stdin.read().strip()[4:])
elif a[0] == "show" and a[-1] == "public-key": print("SRVPUB=")
elif a[0] == "show": print("srvpriv\tsrvpub\t51820\toff"); print("BBB=\tPSKB=\t1.2.3.4:5\t10.66.66.21/32\t1700000000\t100\t200\toff")
elif a[0] == "set":
    extra = sys.stdin.read().strip() if "/dev/stdin" in a else ""
    open(log, "a").write(" ".join(a) + (" psk=" + extra if extra else "") + "\n")
'''


class Conf(unittest.TestCase):
    def setUp(self):
        global w
        import privet as w

    def test_parse(self):
        p = w.parse_peers(CONF)
        self.assertEqual([x["pub"] for x in p], ["AAA=", "BBB=", "CCC="])
        self.assertEqual([x["label"] for x in p], ["", "Petya", "Ноутбук"])
        self.assertEqual(p[1]["psk"], "PSKB=")
        self.assertEqual(p[2]["ip"], "10.66.66.23")

    def test_block_roundtrip(self):
        off = w.set_off(CONF, "BBB=", True)
        self.assertIn("# Petya\n#off# [Peer]\n#off# PublicKey = BBB=", off)
        p = {x["pub"]: x for x in w.parse_peers(off)}
        self.assertTrue(p["BBB="]["off"])
        self.assertFalse(p["CCC="]["off"])
        self.assertEqual(p["BBB="]["label"], "Petya")
        self.assertEqual(p["BBB="]["psk"], "PSKB=")
        self.assertEqual(w.set_off(off, "BBB=", False), CONF)

    def test_add_remove(self):
        t = w.add_block(CONF, "vasya", "DDD=", "10.66.66.24", "PSKD=")
        self.assertEqual(w.parse_peers(t)[-1]["pub"], "DDD=")
        self.assertEqual(w.remove_block(t, "DDD="), CONF)
        gone = w.remove_block(CONF, "BBB=")
        self.assertNotIn("Petya", gone)
        self.assertNotIn("BBB=", gone)
        self.assertEqual([x["pub"] for x in w.parse_peers(gone)], ["AAA=", "CCC="])
        with self.assertRaises(KeyError):
            w.remove_block(CONF, "nope")

    def test_free_ip(self):
        rows = [{"ip": "10.66.66.3"}]
        self.assertEqual(w.free_ip(w.parse_peers(CONF), rows), "10.66.66.4")

    def test_db(self):
        rows = [{"name": "a", "ip": "10.66.66.2", "pub": "AAA=", "created": "", "note": "Вася|iPhone\n"}]
        with tempfile.NamedTemporaryFile("w", delete=False) as f:
            f.write(w.db_lines(rows))
            f.write("old|10.66.66.9|ZZZ=\n")  # wg-manager's 3-field row
        got = w.read_db(f.name)
        os.unlink(f.name)
        self.assertEqual(got[0]["note"], "Вася iPhone")
        self.assertEqual(got[1]["name"], "old")
        self.assertEqual(got[1]["note"], "")

    def test_link(self):
        link = w.build_link("vasya", "PRIV=", "10.66.66.24", "SRVPUB=", "PSK=")
        data = link.split("data=")[1]
        env = json.loads(base64.urlsafe_b64decode(data + "=" * (-len(data) % 4)))
        s = env["settings"]
        self.assertEqual((env["version"], env["type"]), (1, "connection"))
        self.assertEqual((s["privateKey"], s["peerPublicKey"], s["tunnelAddress"], s["presharedKey"]), ("PRIV=", "SRVPUB=", "10.66.66.24/24", "PSK="))
        self.assertTrue(s["useSrtp"])
        # iOS ConnectionSettings: vkLink and peerAddress are non-optional Strings, the rest optional
        self.assertIsInstance(s["vkLink"], str)
        self.assertIsInstance(s["peerAddress"], str)
        self.assertIs(s["vkAuth"], True)

    def test_send_link(self):
        said, real = [], w.link_for
        w.link_for = lambda c, short=False: w.build_link("vasya", "PRIV=", "10.66.66.24", "SRVPUB=", "PSK=", short)
        self.addCleanup(setattr, w, "link_for", real)
        bot = w.Bot("t", {1}, "")
        bot.say = lambda chat, text, buttons=None: said.append(text)
        sent, real_png = [], w.qr_png
        w.qr_png = lambda link: b"\x89PNG" + link.encode()
        self.addCleanup(setattr, w, "qr_png", real_png)
        bot.post = lambda method, data, kind: sent.append((method, data, kind))
        bot.send_link(1, {"name": "vasya", "pub": "k"})
        self.assertEqual(len(said), 2)  # the link comes alone, ready to be forwarded
        self.assertRegex(said[1], r"^<code>privetandrei://import\?data=[\w-]+</code>$")
        method, data, kind = sent[0]  # the picture: read back as any multipart reader does
        parts = email.message_from_bytes(b"Content-Type: " + kind.encode() + b"\r\n\r\n" + data).get_payload()
        self.assertEqual((method, [p.get_param("name", header="content-disposition") for p in parts]), ("sendPhoto", ["chat_id", "caption", "photo"]))
        self.assertEqual(parts[0].get_payload(), "1")
        self.assertEqual(parts[2].get_payload(decode=True), b"\x89PNG" + w.link_for(None, short=True).encode())

    @unittest.skipUnless(shutil.which("qrencode") and shutil.which("zbarimg"), "needs qrencode and zbarimg")
    def test_qr_reads_back(self):
        link = w.build_link("vasya", "k" * 44, "10.66.66.24", "s" * 44, "p" * 44, short=True)
        read = subprocess.run(["zbarimg", "-q", "--raw", "-"], input=w.qr_png(link), capture_output=True).stdout
        self.assertEqual(read.decode().strip(), link)

    def test_line_icons(self):
        c = {"name": "a", "ip": "10.0.0.2", "pub": "k", "note": "", "off": False}
        self.assertTrue(w.line(c, {"handshake": 1000}, now=1010).startswith("🟢"))
        self.assertTrue(w.line(c, None, now=1010).startswith("⚪️"))
        self.assertTrue(w.line(dict(c, name=""), None).startswith("❔"))
        self.assertTrue(w.line(dict(c, off=True), None).startswith("⛔"))

    def test_ago(self):
        self.assertEqual(w.ago(0), "не подключался")
        self.assertEqual(w.ago(1000, now=1000 + 7200), "2 ч назад")


class Lifecycle(unittest.TestCase):
    """add -> block -> unblock -> delete against files in a temp dir and a fake wg."""

    def setUp(self):
        self.d = tempfile.mkdtemp()
        os.makedirs(f"{self.d}/clients")
        bindir = f"{self.d}/bin"
        os.makedirs(bindir)
        with open(f"{bindir}/wg", "w") as f:
            f.write(FAKE_WG)
        os.chmod(f"{bindir}/wg", 0o755)
        os.environ["PATH"] = bindir + os.pathsep + os.environ["PATH"]
        os.environ["FAKE_WG_LOG"] = f"{self.d}/wg.log"
        with open(f"{self.d}/wg0.conf", "w") as f:
            f.write(CONF)
        with open(f"{self.d}/clients/clients.db", "w") as f:
            f.write("petya|10.66.66.21|BBB=|2026-04-26T00:00:00+00:00\n")
        global w
        import privet as w
        w.WG_DIR, w.CONF, w.CLIENTS, w.DB = self.d, f"{self.d}/wg0.conf", f"{self.d}/clients", f"{self.d}/clients/clients.db"

    def wglog(self):
        return open(os.environ["FAKE_WG_LOG"]).read()

    def test_lifecycle(self):
        c = w.add_client("vasya", "Вася, iPhone")
        self.assertEqual(c["ip"], "10.66.66.3")
        self.assertEqual(stat.S_IMODE(os.stat(f"{self.d}/clients/vasya.key").st_mode), 0o600)
        self.assertIn("allowed-ips 10.66.66.3/32 preshared-key /dev/stdin psk=PSK", self.wglog())
        self.assertIn("SRVPUB=", base64.urlsafe_b64decode(w.link_for(c).split("data=")[1] + "==").decode())
        with self.assertRaises(ValueError):
            w.add_client("vasya")
        with self.assertRaises(ValueError):
            w.add_client("../etc")

        w.block(w.find("vasya"), True)
        self.assertTrue(w.find("vasya")["off"])
        self.assertIn(f"peer {c['pub']} remove", self.wglog())
        self.assertEqual(w.find("10.66.66.3")["name"], "vasya")  # still known, IP still reserved
        self.assertEqual(w.free_ip(w.parse_peers(open(w.CONF).read()), w.read_db()), "10.66.66.4")

        w.block(w.find("vasya"), False)
        self.assertFalse(w.find("vasya")["off"])

        w.delete(w.find("vasya"))
        self.assertFalse(os.path.exists(f"{self.d}/clients/vasya.key"))
        self.assertNotIn("vasya", open(w.DB).read())
        self.assertEqual(open(w.CONF).read().strip(), CONF.strip())

    def test_delete_by_buttons(self):
        w.add_client("vasya")
        said = []
        bot = w.Bot("t", {1}, "")
        bot.say = lambda chat, text, buttons=None: said.append((text, [b["callback_data"] for row in buttons or [] for b in row]))
        bot.command(1, "/del")  # a tap on the command sends it without a name
        self.assertIn("del:vasya", said[-1][1])
        self.assertIn("del:petya", said[-1][1])
        bot.act(1, "del:vasya")
        self.assertEqual(said[-1][1], ["del!:vasya", "cancel:"])
        bot.act(1, "del!:vasya")
        self.assertIn("удалён", said[-1][0])
        self.assertNotIn("vasya", [c["name"] for c in w.clients()])
        bot.command(1, "/unblock")
        self.assertEqual(said[-1], ("Таких клиентов нет.", []))
        bot.command(1, "/add")
        self.assertIn("Не хватает имени", said[-1][0])

    def test_identify(self):
        c = w.find("10.66.66.2")
        self.assertEqual(c["name"], "")
        w.identify(c, "dima", "Дима, Android")
        self.assertEqual(w.find("dima")["note"], "Дима, Android")
        with self.assertRaises(ValueError):
            w.identify(w.find("10.66.66.23"), "dima", "")
        self.assertEqual(w.find("petya")["note"], "Petya")  # the conf label stands in for a note
        with self.assertRaises(LookupError):
            w.link_for(w.find("petya"))  # no private key on the server


class Terminal(unittest.TestCase):
    def test_plain(self):
        global w
        import privet as w
        s = w.plain(w.line({"name": "a", "ip": "10.0.0.2", "pub": "k", "note": "A & <B>", "off": True}, None))
        self.assertEqual(s, "заблокирован a 10.0.0.2 — A & <B>")

    def test_link_brings_the_dion_room(self):
        settings = lambda: json.loads(base64.urlsafe_b64decode(w.build_link("v", "k", "10.66.66.2", "s").partition("data=")[2] + "=="))["settings"]
        self.assertNotIn("dionLink", settings())
        old, w.DION_LINK = w.DION_LINK, "https://dion.vc/event/room"
        try:
            self.assertEqual(settings()["dionLink"], "https://dion.vc/event/room")
        finally:
            w.DION_LINK = old

    def test_env_roundtrip(self):
        import privet as w
        with tempfile.TemporaryDirectory() as d:
            real, w.ETC = w.ETC, d
            self.addCleanup(setattr, w, "ETC", real)
            w.write_env("x.env", {"PRIVET_T1": "Мой сервер\nPRIVET_T2=evil", "PRIVET_T3": 5})  # a value cannot add a line
            w.load_env("x.env")
        self.assertEqual(os.environ.pop("PRIVET_T1"), "Мой сервер PRIVET_T2=evil")
        self.assertEqual(os.environ.pop("PRIVET_T3"), "5")
        self.assertNotIn("PRIVET_T2", os.environ)


if __name__ == "__main__":
    sys.path.insert(0, os.path.dirname(__file__))
    unittest.main()
