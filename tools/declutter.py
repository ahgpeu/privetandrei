#!/usr/bin/env python3
"""Strips emoji and decorative Unicode from the tree: one rule for every file,
so a log line and the test that quotes it change alike. Rerun after each merge
from upstream.

    python3 tools/declutter.py [--check] PATH...

- emoji and pictographs (and the space after one) are dropped;
- divider comments ("// ─── Title ───") become "// Title", bare ones go;
- box-drawing, arrows and bullets become ASCII: ─ -, │ |, └ `, → ->, ⇒ =>,
  ← <-, ↔ <->, ▶ >, • -; in Markdown the arrows stay (they are menu paths there);
- Unicode test data is kept: a line with a flag or a ZWJ sequence, and the
  files in KEEP_FILES.

--check changes nothing and exits 1 if anything would change.
"""
import os
import re
import sys

CODE = (".go", ".swift", ".kt", ".kts", ".py", ".sh", ".h", ".m", ".c", ".yml", ".yaml", ".xml", ".gradle", ".plist")
DOCS = (".md",)
SKIP_DIRS = {".git", "build", ".gradle", ".build", "node_modules", "DerivedData", "libs",
             "core"}  # server/core: another upstream, kept as it is
KEEP_FILES = ("pkg/proxy/truncate_test.go",  # byte-length test data on purpose
              "server/privet.py", "server/test_privet.py", "server/README.md")  # status icons are the bot's UI

_E = "[\U0001F000-\U0001FAFF\u2600-\u27BF\u2B00-\u2BFF\u2300-\u23FF]\uFE0F?\u20E3?"
EMOJI_END = re.compile(" ?" + _E + "(?=[\"'`\n)])")  # "done ✓" -> "done": the space before goes with it
EMOJI = re.compile(_E + " ?")
KEEP_LINE = re.compile("[\U0001F1E6-\U0001F1FF‍]")  # flags, ZWJ sequences: Unicode handling under test
DIVIDER = re.compile(r"^(\s*)(//+|#+|--)\s*[─━═]{2,}\s*([^─━═]*?)\s*[─━═]*\s*$")  # a title between rules, nothing after
BOX = str.maketrans({"─": "-", "━": "-", "═": "=", "│": "|", "┃": "|", "└": "`", "├": "|", "┌": "+",
                     "┐": "+", "┘": "+", "┬": "+", "┴": "+", "┼": "+", "▶": ">", "◀": "<", "►": ">",
                     "◄": "<", "•": "-", "️": ""})
ARROWS = [("⇒", "=>"), ("↔", "<->"), ("→", "->"), ("←", "<-"), ("↑ ", ""), ("↓ ", ""), ("↑", "^"), ("↓", "v")]


def clean_line(line, code):
    if KEEP_LINE.search(line):
        return line
    m = DIVIDER.match(line)
    if m:
        indent, marker, title = m.groups()
        return f"{indent}{marker} {title}\n" if title else None
    line = EMOJI.sub("", EMOJI_END.sub("", line)).translate(BOX)
    if code:
        for a, b in ARROWS:
            line = line.replace(a, b)
    else:
        line = re.sub(r"^(\s*)⇒ ", r"\1", line).replace("⇒", "=>")  # a "therefore" marker opening a paragraph
    return line


def clean(text, code):
    out = []
    for line in text.splitlines(keepends=True):
        c = clean_line(line, code)
        if c is not None:
            out.append(c)
    return "".join(out)


def files(paths):
    for root in paths:
        if os.path.isfile(root):
            yield root
            continue
        for d, ds, fs in os.walk(root):
            ds[:] = [x for x in ds if x not in SKIP_DIRS]
            for f in fs:
                if f.endswith(CODE + DOCS):
                    yield os.path.join(d, f)


def main(argv):
    check = "--check" in argv
    paths = [a for a in argv if a != "--check"] or ["."]
    changed = 0
    for p in files(paths):
        if os.path.abspath(p).replace(os.sep, "/").endswith(KEEP_FILES) or os.path.abspath(p) == os.path.abspath(__file__):
            continue
        try:
            with open(p, encoding="utf-8") as f:
                text = f.read()
        except (UnicodeDecodeError, OSError):
            continue
        new = clean(text, not p.endswith(DOCS))
        if new != text:
            changed += 1
            if check:
                print(p)
            else:
                with open(p, "w", encoding="utf-8") as f:
                    f.write(new)
    print(f"{'would change' if check else 'changed'}: {changed} files", file=sys.stderr)
    return 1 if check and changed else 0


if __name__ == "__main__":
    # self-check of the rules
    assert clean_line("// ─── wg0.conf ───\n", True) == "// wg0.conf\n"
    assert clean_line("# ─────────\n", True) is None
    assert clean_line('log("direct: 🚨 GIVING UP")\n', True) == 'log("direct: GIVING UP")\n'
    assert clean_line("// ⚠️ careful\n", True) == "// careful\n"
    assert clean_line('onStatus("Вход выполнен ✓")\n', True) == 'onStatus("Вход выполнен")\n'
    assert clean_line("│   └── file\n", False) == "|   `-- file\n"
    assert clean_line("//   ── ask ──▶ peer\n", True) == "//   -- ask --> peer\n"
    assert clean_line("⇒ **Bump** it\n", False) == "**Bump** it\n"
    assert clean_line('want := "lease 3 → open"\n', True) == 'want := "lease 3 -> open"\n'
    assert clean_line("Настройки → Войти\n", False) == "Настройки → Войти\n"
    assert clean_line('split("x#🇩🇪 Germany")\n', True) == 'split("x#🇩🇪 Germany")\n'
    sys.exit(main(sys.argv[1:]))
