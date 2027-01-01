#!/usr/bin/env python3
"""kb.py DIR RUN note read|list|search ...: one read-only kbnook command for
one run of a trial. It adds the bytes printed to DIR/RUN.log and cuts a long
note where note_read does, which the shell command does not. The index is the
stored index.md, which may be the thing on trial: kbnook itself would show the
one that the notes have now (ADR 15)."""
import json
import pathlib
import re
import subprocess
import sys

LIMIT = 32000

home, run, args = pathlib.Path(sys.argv[1]), sys.argv[2], sys.argv[3:]
if args[:2] not in (["note", "read"], ["note", "list"], ["note", "search"]):
    sys.exit("only: note read, note list, note search")
if any(a.startswith(("--data", "--notebook", "-data", "-notebook")) for a in args):
    sys.exit("the notebook is set for you")
offset = 0
if "--offset" in args:
    i = args.index("--offset")
    offset = int(args[i + 1])
    del args[i : i + 2]
head = b""
r = json.loads((home / "runs.json").read_text())[run]


def kbnook(*more):
    p = subprocess.run(["kbnook", "--data", r["data"], "--notebook", r["notebook"], *args, *more], capture_output=True)
    return p.stdout + p.stderr, p.returncode


index = pathlib.Path(r["data"]) / "bundles" / r["notebook"] / "index.md"
ids = [a.removeprefix("/").removesuffix(".md") for a in args[2:]]  # as kbnook reads them
if args[1] == "read" and "index" in ids and not index.exists():
    out, code = f"no stored index at {index}\n".encode(), 1  # kbnook would make one up
elif args[1] == "read" and "index" in ids:
    text = index.read_bytes().replace(b"\r\n", b"\n").replace(b"\r", b"\n")  # as kbnook reads it
    out, code = re.sub(rb"\A---\n.*?\n---\n\n?", b"", text, flags=re.S), 0
else:
    out, code = kbnook()
    if args[1] == "read" and code == 0 and not {"--raw", "--json"} & set(args):
        # As in note_read, offsets and the limit are about the body, and what
        # is known of the note comes before it every time.
        body, code = kbnook("--raw")
        at = out.rfind(body)
        if code == 0 and at < 0:
            body, code = b"the note changed between two reads; read it again\n", 1
        head, out = out[:at] if code == 0 else b"", body
if args[1] == "read" and not 0 <= offset <= len(out):
    head, out, code = b"", f"offset {offset} is outside the body, which has {len(out)} bytes\n".encode(), 1
elif args[1] == "read":
    inside = lambda i: i < len(out) and out[i] & 0xC0 == 0x80  # of a character
    while inside(offset):
        offset += 1
    end = min(offset + LIMIT, len(out))
    while inside(end):
        end -= 1
    more = f"\n\n[truncated: the note is longer; read on with --offset {end}]\n".encode() if end < len(out) else b""
    out = head + out[offset:end] + more
with (home / f"{run}.log").open("a") as log:
    log.write(json.dumps({"args": args, "bytes": len(out)}) + "\n")
sys.stdout.buffer.write(out)
sys.exit(code)
