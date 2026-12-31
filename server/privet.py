#!/usr/bin/env python3
"""privet: sets up a privet@ndrei server and manages its clients, from the terminal
or from Telegram (`privet bot-run`, admins only).

A client is a [Peer] in the interface's conf plus a row in clients.db
(name|ip|pub|created|note) and the key files next to it. New clients get a
privetandrei:// link, the same for Android and iPhone. Blocking comments the peer's block out of the conf ("#off# ")
and drops it from the running interface, so nothing is lost and unblocking
puts it back.

Stdlib only. Settings come from the environment, then from /etc/privetandrei/*.env.
"""
import argparse
import base64
import fcntl
import functools
import getpass
import ipaddress
import json
import os
import re
import secrets
import shutil
import subprocess
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from datetime import datetime, timezone

ETC = os.environ.get("PRIVET_ETC", "/etc/privetandrei")


def load_env(name):
    try:
        with open(f"{ETC}/{name}") as f:
            for line in f:
                k, eq, v = line.strip().partition("=")
                if eq and not k.startswith("#"):
                    os.environ.setdefault(k.strip(), v.strip())
    except (FileNotFoundError, PermissionError):
        pass


load_env("server.env")

IFACE = os.environ.get("WG_IFACE", "wg0")
WG_DIR = os.environ.get("WG_DIR", "/etc/wireguard")
CONF = os.environ.get("WG_CONF", f"{WG_DIR}/{IFACE}.conf")
CLIENTS = os.environ.get("CLIENTS_DIR", f"{WG_DIR}/clients")
DB = os.environ.get("REGISTRY_FILE", f"{CLIENTS}/clients.db")
SUBNET = os.environ.get("WG_SUBNET_BASE", "10.66.66")
SERVER_ADDR = os.environ.get("SERVER_ADDR", "")  # vk-turn-proxy, not WG's own port
SERVER_NAME = os.environ.get("SERVER_NAME", "privet")
DNS = os.environ.get("DEFAULT_DNS", "1.1.1.1")
DION_LINK = os.environ.get("DION_LINK", "")  # the room of the apps' second way to the server
CONNECTIONS = int(os.environ.get("NUM_CONNECTIONS", "30"))
OFF = "#off# "
NAME_RE = re.compile(r"^[A-Za-z0-9._-]{1,32}$")  # wg-manager's rule: it names the key files
ONLINE_SEC = 180


# the interface's conf

def _logical(line):
    """(commented out by the bot, the line without that prefix)."""
    s = line.strip()
    if s.startswith(OFF.strip()):
        return True, s[len(OFF.strip()):].strip()
    return False, s


def parse_peers(text):
    """The [Peer] blocks, active or commented out with OFF: dicts with pub, ip, psk,
    label (a plain "# ..." line right above), off, and the block's line span [start, end)."""
    L = [_logical(l) for l in text.split("\n")]

    def is_label(j):
        return not L[j][0] and L[j][1].startswith("#") and j + 1 < len(L) and L[j + 1][1] == "[Peer]"

    peers = []
    for i, (off, s) in enumerate(L):
        if s != "[Peer]":
            continue
        start = i - 1 if i > 0 and is_label(i - 1) else i
        p = {"pub": "", "ip": "", "psk": "", "off": off, "label": L[start][1][1:].strip() if start < i else ""}
        end = i + 1
        while end < len(L) and not L[end][1].startswith("[") and not is_label(end):
            k, _, v = L[end][1].partition("=")
            k, v = k.strip().lower(), v.strip()
            if k == "publickey":
                p["pub"] = v
            elif k == "allowedips":
                p["ip"] = v.split(",")[0].split("/")[0].strip()
            elif k == "presharedkey":
                p["psk"] = v
            end += 1
        while end > i + 1 and L[end - 1][1] == "":
            end -= 1
        p["start"], p["end"] = start, end
        peers.append(p)
    return peers


def add_block(text, label, pub, ip, psk=""):
    block = [f"# {label}", "[Peer]", f"PublicKey = {pub}"]
    if psk:
        block.append(f"PresharedKey = {psk}")
    block.append(f"AllowedIPs = {ip}/32")
    return text.rstrip("\n") + "\n\n" + "\n".join(block) + "\n"


def _replace_block(text, pub, fn):
    lines = text.split("\n")
    for p in parse_peers(text):
        if p["pub"] == pub:
            new = fn(lines[p["start"]:p["end"]])
            out = lines[:p["start"]] + new + lines[p["end"]:]
            return re.sub(r"\n{3,}", "\n\n", "\n".join(out)).rstrip("\n") + "\n"
    raise KeyError(pub)


def remove_block(text, pub):
    return _replace_block(text, pub, lambda block: [])


def set_off(text, pub, off):
    """Comments a peer's block out with OFF (its label line stays readable), or back in."""
    def fn(block):
        labelled = len(block) > 1 and not _logical(block[0])[0] and _logical(block[1])[1] == "[Peer]"
        out = []
        for i, l in enumerate(block):
            was_off, plain = _logical(l)
            if (i == 0 and labelled) or not l.strip():
                out.append(l)
            elif off:
                out.append(l if was_off else OFF + l)
            else:
                out.append(plain if was_off else l)
        return out
    return _replace_block(text, pub, fn)


# clients.db

def read_db(path=None):
    rows = []
    try:
        with open(path or DB) as f:
            for line in f:
                parts = line.rstrip("\n").split("|")
                if len(parts) >= 3 and parts[0]:
                    parts += [""] * (5 - len(parts))
                    rows.append({"name": parts[0], "ip": parts[1], "pub": parts[2], "created": parts[3], "note": parts[4]})
    except FileNotFoundError:
        pass
    return rows


def db_lines(rows):
    clean = lambda s: re.sub(r"[|\r\n]", " ", s).strip()
    return "".join(f"{r['name']}|{r['ip']}|{r['pub']}|{r['created']}|{clean(r['note'])}\n" for r in rows)


def free_ip(peers, rows):
    taken = {p["ip"] for p in peers} | {r["ip"] for r in rows} | {f"{SUBNET}.1"}
    for i in range(2, 255):
        if f"{SUBNET}.{i}" not in taken:
            return f"{SUBNET}.{i}"
    raise RuntimeError("свободных адресов в подсети не осталось")


# the app's link

def build_link(name, priv, ip, server_pub, psk="", short=False):
    """privetandrei://import?data=… of type "connection" (quick_link.py's format): one new SRTP server in the app.
    Short, for a QR code: without what every app that scans takes for granted, so that the code is less dense."""
    s = {
        "serverName": SERVER_NAME, "peerAddress": SERVER_ADDR, "peerPublicKey": server_pub,
        "privateKey": priv, "tunnelAddress": f"{ip}/24", "dnsServers": DNS,
        "numConnections": CONNECTIONS, "useSrtp": True, "useDTLS": True, "useUDP": False,
        "useWrap": False, "useWrapA": False, "useWrapS": False, "obfProfile": "rtpopus",
        # the iOS app refuses a connection link without vkLink (a required String there); "" keeps the
        # device's own call links, on iOS and Android alike
        "vkLink": "",
        # VK login on: anonymous call join no longer works, so the app asks to sign in to VK
        "vkAuth": True,
    }
    if psk:
        s["presharedKey"] = psk
    if DION_LINK:
        s["dionLink"] = DION_LINK
    if short:
        for k in ("useUDP", "useWrap", "useWrapA", "useWrapS", "obfProfile"):
            del s[k]
    raw = json.dumps({"version": 1, "type": "connection", "settings": s}, separators=(",", ":"), sort_keys=True, ensure_ascii=not short)
    return "privetandrei://import?data=" + base64.urlsafe_b64encode(raw.encode()).decode().rstrip("=")


# the server

def sh(*args, data=None):
    return subprocess.run(args, input=data, capture_output=True, text=True, check=True).stdout.strip()


def read(path):
    with open(path) as f:
        return f.read()


def write_private(path, text):
    fd = os.open(path + ".tmp", os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(fd, "w") as f:
        f.write(text)
    os.replace(path + ".tmp", path)


def locked(fn):
    """One edit at a time: the terminal and the bot are two processes over the same files."""
    @functools.wraps(fn)
    def wrap(*a, **kw):
        with open(f"{CLIENTS}/.lock", "w") as f:
            fcntl.flock(f, fcntl.LOCK_EX)
            return fn(*a, **kw)
    return wrap


def save_conf(text):
    shutil.copy2(CONF, CONF + ".bot-bak")  # the last state before the bot's edit
    write_private(CONF, text)


def live():
    """pub -> {handshake (unix), rx, tx, endpoint} from the running interface."""
    out = {}
    for line in sh("wg", "show", IFACE, "dump").splitlines()[1:]:
        f = line.split("\t")
        out[f[0]] = {"endpoint": f[2], "handshake": int(f[4]), "rx": int(f[5]), "tx": int(f[6])}
    return out


def wg_add(pub, ip, psk):
    args = ["wg", "set", IFACE, "peer", pub, "allowed-ips", f"{ip}/32"]
    if psk:
        args += ["preshared-key", "/dev/stdin"]
    sh(*args, data=(psk + "\n") if psk else None)


def clients():
    """Every peer of wg0.conf with its registry row (if any), sorted by address."""
    conf = read(CONF)
    rows = {r["pub"]: r for r in read_db()}
    out = []
    for p in parse_peers(conf):
        r = rows.get(p["pub"], {})
        out.append({**p, "name": r.get("name", ""), "note": r.get("note", "") or p["label"], "created": r.get("created", "")})
    return sorted(out, key=lambda c: tuple(int(x) for x in c["ip"].split(".")) if c["ip"] else (999,))


def find(arg):
    arg = arg.strip()
    for c in clients():
        if arg in (c["name"], c["ip"]) or (len(arg) >= 8 and c["pub"].startswith(arg)):
            return c
    raise LookupError(f"клиента «{arg}» нет")


@locked
def add_client(name, note=""):
    if not NAME_RE.match(name):
        raise ValueError("имя — латиница, цифры, . _ -, до 32 символов (из него делаются имена файлов)")
    rows = read_db()
    if any(r["name"] == name for r in rows) or os.path.exists(f"{CLIENTS}/{name}.key"):
        raise ValueError(f"клиент «{name}» уже есть")
    conf = read(CONF)
    ip = free_ip(parse_peers(conf), rows)
    priv = sh("wg", "genkey")
    pub = sh("wg", "pubkey", data=priv + "\n")
    psk = sh("wg", "genpsk")
    for ext, v in (("key", priv), ("pub", pub), ("psk", psk)):
        write_private(f"{CLIENTS}/{name}.{ext}", v + "\n")
    save_conf(add_block(conf, note or name, pub, ip, psk))
    rows.append({"name": name, "ip": ip, "pub": pub, "created": datetime.now(timezone.utc).isoformat(timespec="seconds"), "note": note})
    write_private(DB, db_lines(rows))
    wg_add(pub, ip, psk)
    return find(name)


def link_for(c, short=False):
    if not c["name"] or not os.path.exists(f"{CLIENTS}/{c['name']}.key"):
        raise LookupError("закрытого ключа этого клиента на сервере нет — ссылку не собрать. Можно удалить его и завести заново")
    priv = read(f"{CLIENTS}/{c['name']}.key").strip()
    return build_link(c["name"], priv, c["ip"], sh("wg", "show", IFACE, "public-key"), c["psk"], short)


def qr_png(link):
    return subprocess.run(["qrencode", "-t", "PNG", "-l", "L", "-s", "8", "-m", "4", "-o", "-"], input=link.encode(), capture_output=True, check=True).stdout


@locked
def block(c, off):
    save_conf(set_off(read(CONF), c["pub"], off))
    if off:
        sh("wg", "set", IFACE, "peer", c["pub"], "remove")
    else:
        wg_add(c["pub"], c["ip"], c["psk"])


@locked
def delete(c):
    save_conf(remove_block(read(CONF), c["pub"]))
    sh("wg", "set", IFACE, "peer", c["pub"], "remove")
    write_private(DB, db_lines([r for r in read_db() if r["pub"] != c["pub"]]))
    if c["name"] and NAME_RE.match(c["name"]):
        for ext in ("key", "pub", "psk", "conf", "png"):
            try:
                os.remove(f"{CLIENTS}/{c['name']}.{ext}")
            except FileNotFoundError:
                pass


@locked
def identify(c, name, note):
    """Gives a peer that has no registry row (made by hand) a name and a note."""
    if not NAME_RE.match(name):
        raise ValueError("имя — латиница, цифры, . _ -, до 32 символов")
    rows = read_db()
    if any(r["name"] == name and r["pub"] != c["pub"] for r in rows):
        raise ValueError(f"имя «{name}» уже занято")
    mine = [r for r in rows if r["pub"] == c["pub"]]
    if mine:
        mine[0]["name"], mine[0]["note"] = name, note or mine[0]["note"]
    else:
        rows.append({"name": name, "ip": c["ip"], "pub": c["pub"], "created": "", "note": note})
    write_private(DB, db_lines(rows))


# texts

def ago(ts, now=None):
    if not ts:
        return "не подключался"
    s = int((now or time.time()) - ts)
    for unit, n in (("д", 86400), ("ч", 3600), ("мин", 60)):
        if s >= n:
            return f"{s // n} {unit} назад"
    return "только что"


def size(b):
    for unit, n in (("ГБ", 1 << 30), ("МБ", 1 << 20), ("КБ", 1 << 10)):
        if b >= n:
            return f"{b / n:.1f} {unit}"
    return f"{b} Б"


def title(c):
    return c["name"] or f"без имени ({c['pub'][:8]}…)"


def line(c, st, now=None):
    if c["off"]:
        icon = "⛔"
    elif st and st["handshake"] and (now or time.time()) - st["handshake"] < ONLINE_SEC:
        icon = "🟢"
    else:
        icon = "⚪️" if c["name"] else "❔"
    seen = "" if c["off"] else " · " + ago(st["handshake"] if st else 0, now)
    note = f" — {c['note']}" if c["note"] and c["note"] != c["name"] else ""
    return f"{icon} <b>{esc(title(c))}</b> {c['ip']}{esc(note)}{seen}"


def card(c, st):
    out = [line(c, st), f"Ключ: <code>{c['pub']}</code>"]
    if st and not c["off"]:
        out.append(f"Трафик: ↓ {size(st['rx'])} от клиента, ↑ {size(st['tx'])} к нему")
        if st["endpoint"] not in ("(none)", ""):
            out.append(f"Откуда: {esc(st['endpoint'])}")
    if c["created"]:
        out.append(f"Заведён: {c['created'][:10]}")
    if not c["name"]:
        out.append(f"Неизвестный клиент. Дать имя: <code>/name {c['ip']} имя заметка</code>")
    return "\n".join(out)


def esc(s):
    return s.replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")


HELP = """Клиенты WireGuard на {server}.

/list — все клиенты: 🟢 на связи, ⚪️ давно не было, ⛔ заблокирован, ❔ без имени
/add <code>имя</code> [заметка] — новый клиент, бот пришлёт ссылку и QR-код для приложения
/c <code>имя|IP</code> — карточка клиента с кнопками
/link <code>имя</code> — ссылка ещё раз
/block <code>имя</code>, /unblock <code>имя</code>
/del <code>имя</code> — удалить (спросит подтверждение)
/name <code>IP</code> <code>имя</code> [заметка] — назвать клиента без имени
/note <code>имя</code> текст — заметка (кто это)

Имя можно не писать: на /c, /link, /block, /unblock и /del бот покажет список, нажмите в нём на нужного.
Имя — латиница, цифры, точка, _ и -. Заметка — что угодно, например «рабочий телефон»."""


# Telegram

class Bot:
    def __init__(self, token, admins, proxy):
        self.url = f"https://api.telegram.org/bot{token}/"
        self.admins = admins
        handlers = [urllib.request.ProxyHandler({"https": proxy})] if proxy else []
        self.http = urllib.request.build_opener(*handlers)

    def call(self, method, **params):
        return self.post(method, json.dumps(params).encode(), "application/json")

    def post(self, method, data, kind):
        req = urllib.request.Request(self.url + method, data=data, headers={"Content-Type": kind})
        with self.http.open(req, timeout=70) as r:
            out = json.load(r)
        if not out.get("ok"):
            raise RuntimeError(out.get("description", "telegram error"))
        return out["result"]

    def say(self, chat, text, buttons=None):
        p = {"chat_id": chat, "text": text, "parse_mode": "HTML", "disable_web_page_preview": True}
        if buttons:
            p["reply_markup"] = {"inline_keyboard": buttons}
        return self.call("sendMessage", **p)

    def picture(self, chat, png, caption):
        """sendPhoto with the file itself: urllib has no multipart of its own."""
        edge = secrets.token_hex(16)
        part = lambda name, more="": f'--{edge}\r\nContent-Disposition: form-data; name="{name}"{more}\r\n\r\n'.encode()
        body = (part("chat_id") + str(chat).encode() + b"\r\n" + part("caption") + caption.encode() + b"\r\n"
                + part("photo", '; filename="qr.png"\r\nContent-Type: image/png') + png + f"\r\n--{edge}--\r\n".encode())
        return self.post("sendPhoto", body, f"multipart/form-data; boundary={edge}")

    def buttons(self, c):
        key = c["name"] or c["ip"]
        row = []
        if c["name"] and not c["off"]:
            row.append({"text": "🔗 Ссылка", "callback_data": f"link:{key}"})
        row.append({"text": "✅ Разблокировать" if c["off"] else "⛔ Заблокировать", "callback_data": f"{'unblock' if c['off'] else 'block'}:{key}"})
        row.append({"text": "🗑 Удалить", "callback_data": f"del:{key}"})
        return [row]

    def pick(self, chat, what):
        """A command sent without a name, as a tap on it in the help or the menu does: the clients as buttons."""
        ask = {"c": "Чью карточку показать?", "link": "Чью ссылку прислать?", "block": "Кого заблокировать?",
               "unblock": "Кого разблокировать?", "del": "Кого удалить?"}.get(what)
        if not ask:
            return self.say(chat, "Не хватает имени. /help — список команд.")
        all_ = [c for c in clients() if {"block": not c["off"], "unblock": c["off"], "link": bool(c["name"])}.get(what, True)]
        if not all_:
            return self.say(chat, "Таких клиентов нет.")
        keys = [{"text": c["name"] or c["ip"], "callback_data": f"{what}:{c['name'] or c['ip']}"} for c in all_[:100]]  # Telegram's limit
        more = "" if len(all_) <= 100 else f"\nЗдесь первые 100, остальных — командой /{what} <code>имя</code>."
        self.say(chat, ask + more, [keys[i:i + 2] for i in range(0, len(keys), 2)])

    def show(self, chat, c):
        self.say(chat, card(c, live().get(c["pub"])), self.buttons(c))

    def send_link(self, chat, c):
        link = link_for(c)
        self.say(chat, f"Ссылка для <b>{esc(title(c))}</b>, подходит для Android и iPhone. Её вставляют в приложении privet@ndrei: "
                       "«Настройки» → «Вставить ссылку». В ней закрытый ключ: только для одного устройства, больше никому не отправляйте.")
        self.say(chat, f"<code>{link}</code>")
        self.picture(chat, qr_png(link_for(c, short=True)), "Та же ссылка QR-кодом: «Настройки» → «Сканировать QR-код».")

    def command(self, chat, text):
        cmd, _, rest = text.strip().partition(" ")
        cmd = cmd.split("@")[0].lower()
        args = rest.split()
        if cmd in ("/start", "/help"):
            return self.say(chat, HELP.format(server=esc(SERVER_NAME)))
        if cmd == "/list":
            st, now = live(), time.time()
            all_ = clients()
            body = "\n".join(line(c, st.get(c["pub"]), now) for c in all_) or "Клиентов нет."
            on = sum(1 for c in all_ if not c["off"] and st.get(c["pub"], {}).get("handshake", 0) > now - ONLINE_SEC)
            return self.say(chat, f"Клиентов: {len(all_)}, на связи: {on}\n\n{body}")
        if not args:
            return self.pick(chat, cmd[1:])
        if cmd == "/add":
            c = add_client(args[0], " ".join(args[1:]))
            self.say(chat, f"Заведён клиент <b>{esc(c['name'])}</b>, адрес {c['ip']}.")
            return self.send_link(chat, c)
        if cmd == "/name":
            if len(args) < 2:
                return self.say(chat, "Формат: /name IP имя [заметка]")
            c = find(args[0])
            identify(c, args[1], " ".join(args[2:]))
            return self.show(chat, find(args[1]))
        c = find(args[0])
        if cmd == "/c":
            return self.show(chat, c)
        if cmd == "/link":
            return self.send_link(chat, c)
        if cmd in ("/block", "/unblock"):
            return self.act(chat, f"{cmd[1:]}:{args[0]}")
        if cmd == "/del":
            return self.act(chat, f"del:{args[0]}")
        if cmd == "/note":
            if not c["name"]:
                return self.say(chat, f"Сначала дайте имя: /name {c['ip']} имя")
            identify(c, c["name"], " ".join(args[1:]))
            return self.show(chat, find(c["name"]))
        return self.say(chat, "Не знаю такой команды. /help — список.")

    def act(self, chat, data):
        what, _, key = data.partition(":")
        if what == "cancel":
            return self.say(chat, "Отменено.")
        c = find(key)
        if what == "c":
            return self.show(chat, c)
        if what == "link":
            return self.send_link(chat, c)
        if what == "block":
            if c["off"]:
                return self.say(chat, f"{esc(title(c))} уже заблокирован.")
            block(c, True)
            self.say(chat, f"⛔ {esc(title(c))} заблокирован: сервер его больше не пускает. Ключи сохранены.")
        elif what == "unblock":
            if not c["off"]:
                return self.say(chat, f"{esc(title(c))} не заблокирован.")
            block(c, False)
            self.say(chat, f"✅ {esc(title(c))} снова может подключаться.")
        elif what == "del":
            return self.say(chat, f"Удалить <b>{esc(title(c))}</b> ({c['ip']})? Ключи будут стёрты, старая ссылка перестанет работать навсегда.",
                            [[{"text": "Да, удалить", "callback_data": f"del!:{key}"}, {"text": "Отмена", "callback_data": "cancel:"}]])
        elif what == "del!":
            delete(c)
            return self.say(chat, f"🗑 {esc(title(c))} удалён.")
        return self.show(chat, find(key))

    def handle(self, u):
        msg = u.get("message") or {}
        cb = u.get("callback_query") or {}
        who = (msg.get("from") or cb.get("from") or {}).get("id")
        if who not in self.admins:
            if who:
                log(f"ignored update from {who}")
            return
        if cb:
            self.call("answerCallbackQuery", callback_query_id=cb["id"])
            chat, run = cb["message"]["chat"]["id"], lambda: self.act(cb["message"]["chat"]["id"], cb.get("data", ""))
        elif msg.get("text", "").startswith("/"):
            chat, run = msg["chat"]["id"], lambda: self.command(msg["chat"]["id"], msg["text"])
        else:
            return
        try:
            run()
        except (LookupError, ValueError, RuntimeError) as e:
            self.say(chat, f"⚠️ {esc(str(e))}")
        except subprocess.CalledProcessError as e:
            log(f"command failed: {e.cmd[:3]} {e.stderr.strip()[:200]}")
            self.say(chat, f"⚠️ команда на сервере не выполнилась: {esc(e.stderr.strip()[:200])}")

    def run(self):
        self.call("setMyCommands", commands=[
            {"command": "list", "description": "все клиенты"}, {"command": "add", "description": "новый клиент: /add имя [заметка]"},
            {"command": "c", "description": "карточка клиента"}, {"command": "link", "description": "ссылка ещё раз"},
            {"command": "del", "description": "удалить клиента"}, {"command": "help", "description": "справка"}])
        offset = 0
        while True:
            try:
                for u in self.call("getUpdates", offset=offset, timeout=50, allowed_updates=["message", "callback_query"]):
                    offset = u["update_id"] + 1
                    self.handle(u)
            except Exception as e:  # a network blip must not kill the bot; systemd restarts it on a crash anyway
                log(f"poll error: {type(e).__name__}: {str(e)[:200]}")
                time.sleep(5)


def log(s):
    print(s, flush=True)


# setup

def systemctl(*args):
    if subprocess.run(("systemctl",) + args).returncode:
        raise RuntimeError(f"служба не запустилась, причина: journalctl -n 20 -u {args[-1]}")


def public_ip():
    """The address of the default route's interface, if the internet can reach it."""
    m = re.search(r"src (\S+)", sh("ip", "-4", "route", "get", "1.1.1.1"))
    return m[1] if m and ipaddress.ip_address(m[1]).is_global else ""


def udp_port_free(port):
    return not re.search(rf":{port}\s", sh("ss", "-Hlnu"))


def subnet_free(base):
    net = ipaddress.ip_network(f"{base}.0/24")
    return not any(net.overlaps(ipaddress.ip_interface(a).network) for a in re.findall(r"inet (\S+)", sh("ip", "-4", "-o", "addr")))


def ask(question, default=""):
    if not sys.stdin.isatty():
        return default
    return input(f"{question}{f' [{default}]' if default else ''}: ").strip() or default


def write_env(name, values):
    one_line = lambda v: " ".join(str(v).split())
    write_private(f"{ETC}/{name}", "".join(f"{k}={one_line(v)}\n" for k, v in values.items()))


def setup(a):
    """Safe to run again: the keys and the clients stay, only the address, port and name change."""
    iface = "privet0"
    conf, first = f"{WG_DIR}/{iface}.conf", not os.path.exists(f"{WG_DIR}/{iface}.conf")
    old_host, _, old_port = SERVER_ADDR.rpartition(":")
    host = a.addr or old_host or ask("Адрес сервера, по которому вы к нему подключались (IP или домен)", public_ip()) or public_ip()
    if not re.fullmatch(r"[A-Za-z0-9.-]+", host):
        raise ValueError("не удалось узнать публичный адрес сервера: укажите его, privet setup --addr АДРЕС")
    port = a.port or int(old_port or 56000)
    if not 1 <= port <= 65535:
        raise ValueError(f"порт {port}: нужен от 1 до 65535")
    if port != int(old_port or 0) and not udp_port_free(port):
        raise ValueError(f"UDP-порт {port} занят: выберите другой, --port")
    dion = DION_LINK if a.dion is None else a.dion.strip()
    if first and a.dion is None:
        dion = dion or ask("Своя комната DION, второй путь к серверу кроме VK: ссылка https://dion.vc/event/… (нет — просто Enter)")
    if dion and not re.fullmatch(r"https://dion\.vc/event/[\w-]+/?", dion, re.A):
        raise ValueError("комната DION — ссылка вида https://dion.vc/event/…")
    name = a.name or os.environ.get("SERVER_NAME") or ask("Имя сервера в приложении", "privet")

    if first:
        base = a.subnet or "10.66.66"
        ipaddress.ip_network(f"{base}.0/24")
        if not subnet_free(base):
            raise ValueError(f"сеть {base}.0/24 на этом сервере уже есть: выберите другую, например --subnet 10.77.77")
        wg_port = next(p for p in range(51820, 51900) if p != port and udp_port_free(p))
        os.makedirs(f"{WG_DIR}/{iface}", mode=0o700, exist_ok=True)
        write_private(conf, "\n".join([
            "[Interface]", f"Address = {base}.1/24", "MTU = 1280", f"ListenPort = {wg_port}", f"PrivateKey = {sh('wg', 'genkey')}",
            ""]))
    else:
        text = read(conf)
        base = re.search(r"^Address\s*=\s*(\d+\.\d+\.\d+)\.", text, re.M)[1]
        wg_port = int(re.search(r"^ListenPort\s*=\s*(\d+)", text, re.M)[1])
        if a.subnet and a.subnet != base:
            raise ValueError(f"у клиентов уже адреса из {base}.0/24: сеть после установки не меняется")

    os.makedirs(ETC, exist_ok=True)
    write_env("server.env", {
        "SERVER_ADDR": f"{host}:{port}", "SERVER_NAME": name, "LISTEN_PORT": port, "WG_PORT": wg_port,
        "WG_IFACE": iface, "WG_SUBNET_BASE": base, "CLIENTS_DIR": f"{WG_DIR}/{iface}",
        **({"DION_LINK": dion} if dion else {})})
    if shutil.which("ufw") and "Status: active" in sh("ufw", "status"):
        sh("ufw", "allow", f"{port}/udp")
    systemctl("enable", "--quiet", "--now", f"wg-quick@{iface}")
    systemctl("enable", "--quiet", "privetandrei-server")
    systemctl("restart", "privetandrei-server")
    print(f"Сервер «{name}» работает: {host}:{port}/udp.")
    print("Если у хостинга есть свой файрвол, откройте в нём этот порт (UDP).")
    if first:
        print("Первый клиент:  sudo privet add ИМЯ")
    elif f"{host}:{port}" != SERVER_ADDR:
        print("Адрес сменился: клиентам нужны новые ссылки, sudo privet link ИМЯ")
    elif dion != DION_LINK:
        print("Комната DION теперь будет в ссылках клиентов." if dion else "Комнаты DION в ссылках больше не будет.", "Тем, кто уже подключён, пришлите ссылку ещё раз: privet link ИМЯ")


def lan(on):
    """May the clients see each other? The marker is read by debian/net each time the interface goes up."""
    if on:
        write_private(f"{ETC}/lan", "")
    elif os.path.exists(f"{ETC}/lan"):
        os.remove(f"{ETC}/lan")
    if not subprocess.run(["systemctl", "is-active", "-q", f"wg-quick@{IFACE}"]).returncode:
        for way in ("down", "up"):
            sh("/usr/lib/privetandrei/net", way, IFACE)


def bot_setup(a):
    token = os.environ.get("BOT_TOKEN") or getpass.getpass("Токен бота от @BotFather (не отображается): ").strip()
    if not re.fullmatch(r"\d+:[\w-]+", token):
        raise ValueError("это не похоже на токен бота: он вида 123456:ABC…")
    admins = a.admins or ask("Telegram ID админов через запятую (узнать свой: @userinfobot)")
    if not re.fullmatch(r"\d+([, ]+\d+)*", admins):
        raise ValueError("нужен хотя бы один числовой ID")
    try:
        who = Bot(token, set(), a.proxy).call("getMe")["username"]
    except urllib.error.HTTPError as e:
        raise ValueError("Telegram не принял токен: проверьте его у @BotFather" if e.code in (401, 404) else f"Telegram ответил ошибкой {e.code}")
    except OSError as e:
        raise ValueError(f"Telegram с этого сервера недоступен ({e}). Нужен http-прокси: privet bot-setup --proxy http://АДРЕС:ПОРТ")
    write_env("bot.env", {"BOT_TOKEN": token, "ADMIN_IDS": admins, "TG_PROXY": a.proxy})
    systemctl("enable", "--quiet", "privetandrei-bot")
    systemctl("restart", "privetandrei-bot")
    print(f"Бот @{who} запущен. Напишите ему /help. Журнал: journalctl -u privetandrei-bot")


# the terminal

def plain(html):
    """A bot text for the terminal: no tags, no icons."""
    s = re.sub(r"</?(b|code)>", "", html)
    for icon, word in (("🟢", "на связи   "), ("⚪️", "не на связи"), ("⛔", "заблокирован"), ("❔", "без имени  ")):
        s = s.replace(icon, word)
    return s.replace("↓ ", "").replace("↑ ", "").replace("&lt;", "<").replace("&gt;", ">").replace("&amp;", "&")


def print_link(c, qr=False):
    link = link_for(c)
    print(link)
    if qr:
        subprocess.run(["qrencode", "-t", "ansiutf8", "-l", "L", "-m", "2"], input=link_for(c, short=True), text=True, check=True)
    print("\nВ ссылке закрытый ключ: она для одного устройства, другим её не давайте.", file=sys.stderr)


def cli(argv):
    p = argparse.ArgumentParser(prog="privet", description="Сервер privet@ndrei: установка и клиенты.")
    sub = p.add_subparsers(dest="cmd", required=True, metavar="КОМАНДА")

    def cmd(name, help, *names, **kw):
        q = sub.add_parser(name, help=help, description=help)
        for n in names:
            q.add_argument(n, metavar="ИМЯ" if n == "client" else n.upper(), **kw.get(n, {}))
        return q

    q = cmd("setup", "настроить сервер (повторный запуск меняет адрес, порт и имя)")
    q.add_argument("--addr", help="публичный IP или домен"), q.add_argument("--port", type=int, help="UDP-порт, по умолчанию 56000")
    q.add_argument("--name", help="имя сервера в приложении"), q.add_argument("--subnet", help="первые три числа сети клиентов, по умолчанию 10.66.66")
    q.add_argument("--dion", metavar="ССЫЛКА", help="своя комната DION, второй путь к серверу кроме VK; пустая строка убирает её")
    cmd("status", "работает ли сервер")
    cmd("list", "все клиенты")
    cmd("add", "новый клиент и ссылка для него", "client", "note", note={"nargs": "*"}).add_argument("--qr", action="store_true", help="показать и QR-код")
    cmd("show", "карточка клиента", "client")
    cmd("link", "ссылка клиента ещё раз", "client")
    cmd("qr", "ссылка QR-кодом", "client")
    cmd("block", "не пускать клиента, ключи сохранить", "client")
    cmd("unblock", "снова пускать", "client")
    cmd("del", "удалить клиента и его ключи навсегда", "client").add_argument("-y", action="store_true", help="не спрашивать")
    cmd("note", "заметка: кто это", "client", "text", text={"nargs": "+"})
    cmd("lan", "видят ли клиенты друг друга, как в домашней сети: on или off", "state", state={"choices": ("on", "off")})
    q = cmd("bot-setup", "включить управление через Telegram")
    q.add_argument("--admins", help="Telegram ID через запятую"), q.add_argument("--proxy", default="", help="http-прокси, если Telegram с сервера закрыт")
    cmd("bot-run", "запустить бота (это делает служба)")
    a = p.parse_args(argv)

    if os.geteuid() != 0:
        raise PermissionError(f"нужны права root: sudo privet {a.cmd}")
    if a.cmd == "setup":
        return setup(a)
    if not SERVER_ADDR:
        raise ValueError("сервер ещё не настроен: sudo privet setup")
    if a.cmd == "bot-setup":
        return bot_setup(a)
    if a.cmd == "bot-run":
        return bot_run()
    if a.cmd == "lan":
        lan(a.state == "on")
        return print("Клиенты видят друг друга." if a.state == "on" else "Клиенты не видят друг друга.")
    if a.cmd == "status":
        print(f"{SERVER_NAME}, {SERVER_ADDR}")
        bad = 0
        for unit in (f"wg-quick@{IFACE}", "privetandrei-server") + (("privetandrei-bot",) if os.path.exists(f"{ETC}/bot.env") else ()):
            state = subprocess.run(["systemctl", "is-active", unit], capture_output=True, text=True).stdout.strip()
            bad |= state != "active"
            print(f"{unit}: {state}")
        print(f"клиенты видят друг друга: {'да' if os.path.exists(f'{ETC}/lan') else 'нет'}")
        return bad
    if a.cmd == "list":
        st = live()
        print("\n".join(plain(line(c, st.get(c["pub"]))) for c in clients()) or "Клиентов пока нет: sudo privet add ИМЯ")
    elif a.cmd == "add":
        c = add_client(a.client, " ".join(a.note))
        print(f"Клиент {c['name']}, адрес {c['ip']}. Ссылка для приложения:\n")
        print_link(c, a.qr)
    else:
        c = find(a.client)
        if a.cmd in ("link", "qr"):
            return print_link(c, a.cmd == "qr")
        if a.cmd == "note":
            identify(c, c["name"], " ".join(a.text))
        elif a.cmd == "del":
            if not a.y and ask(f"Удалить {title(c)} ({c['ip']}) навсегда? Введите «да»").lower() != "да":
                raise ValueError("не удалён: нужно ответить «да» или добавить -y")
            delete(c)
            return print(f"{title(c)} удалён.")
        elif a.cmd != "show" and c["off"] != (a.cmd == "block"):
            block(c, a.cmd == "block")
        c = find(c["ip"])
        print(plain(card(c, live().get(c["pub"]))))


def bot_run():
    load_env("bot.env")
    token = os.environ.get("BOT_TOKEN", "")
    admins = {int(x) for x in os.environ.get("ADMIN_IDS", "").replace(",", " ").split()}
    if not token or not admins:
        raise ValueError("BOT_TOKEN и ADMIN_IDS не заданы: sudo privet bot-setup")
    Bot(token, admins, os.environ.get("TG_PROXY", "")).run()


if __name__ == "__main__":
    try:
        sys.exit(cli(sys.argv[1:]))
    except (LookupError, ValueError, RuntimeError, PermissionError) as e:
        sys.exit(f"privet: {e}")
    except subprocess.CalledProcessError as e:
        sys.exit(f"privet: не выполнилось: {' '.join(e.cmd[:3])}: {(e.stderr or '').strip()[:300]}")
    except KeyboardInterrupt:
        sys.exit(130)
