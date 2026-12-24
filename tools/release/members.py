"""Record every team member's pane and process, or compare with an earlier record. Reads only.

members.py save <file>
members.py compare <file> [team ...]
"""

from concurrent.futures import ThreadPoolExecutor
import json
from pathlib import Path
import subprocess as sp
import sys


def rex(*argv):
    return json.loads(sp.check_output(["rex", *argv], text=True))


def teams():
    rows = [r.split() for r in sp.check_output(["ps", "-axo", "command="], text=True).splitlines()]
    return sorted({r[2] for r in rows if len(r) > 2 and Path(r[0]).name == "hergy" and r[1] == "turns"})


def members(team):
    seen = json.loads(sp.check_output(["hergy", "status", team, "--json"], text=True))
    return team, {m["name"]: m["state"] for m in seen["members"]}, {k: v for k, v in seen.items() if k not in ("members", "team", "definition")}


def blocks():
    found = {}
    for session in rex("list", "--json")["sessions"]:
        sid = session["session_id"]
        for window in rex("api", "call", "-s", sid, "session.view").get("windows", []):
            for layer in window.get("layers", []):
                for b in layer.get("blocks", []):
                    if b.get("label"):
                        found.setdefault(b["label"], []).append((sid, b["block_id"]))
    return found


def pid(pane):
    seen = rex("block", "call", "-s", pane[0], "-b", pane[1], "process")
    fg, child = seen.get("foreground") or {}, seen.get("child") or {}
    return {"block": pane[1], "child": child.get("pid"), "child_name": child.get("name"), "foreground": fg.get("name"), "foreground_pid": fg.get("pid")}


def read(names):
    where = blocks()
    with ThreadPoolExecutor(6) as pool:
        out = {}
        for team, states, rest in pool.map(members, names):
            out[team] = {"rest": rest, "members": {n: {"state": s, "panes": [pid(p) for p in where.get(n, [])]} for n, s in states.items()}}
    return out


def main():
    mode, file, names = sys.argv[1], Path(sys.argv[2]), sys.argv[3:]
    if mode == "save":
        now = read(names or teams())
        file.write_text(json.dumps(now, indent=1))
        for team, t in now.items():
            print(f"{team:24}", t["rest"] or "", " ".join(f"{n.removeprefix(team + '-')}={m['state']}" + ("" if len(m["panes"]) == 1 else f"({len(m['panes'])} panes)") for n, m in t["members"].items()))
        return
    before = json.loads(file.read_text())
    now, bad = read(names or list(before)), 0
    for team, t in now.items():
        for n, m in before[team]["members"].items():
            new = t["members"].get(n)
            if new is None or new["panes"] != m["panes"]:
                bad += 1
                print("CHANGED", n, m["panes"], "->", new and new["panes"])
        print(f"{team:24} members {len(before[team]['members'])} compared |", t["rest"] or "", " ".join(f"{n.removeprefix(team + '-')}={m['state']}" for n, m in t["members"].items()))
    raise SystemExit(bool(bad))


main()
