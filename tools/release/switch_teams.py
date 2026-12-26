"""Switch the watchers of the named teams one at a time. Stops at the first difference.

switch_teams.py [--working-ok] [--rollback] <team> ...
"""

import json
import os
from pathlib import Path
import re
import subprocess as sp
import sys
import tempfile
import time

from turn_rollback import pending_questions

HERE = Path(__file__).parent
STATE = Path(os.environ.get("XDG_STATE_HOME") or Path.home() / ".local/state") / "hergy"
KEEP = ("holder", "from", "why", "opened", "pending", "asked", "told")
TURN_STARTED = re.compile(r"\d{2}:\d{2}:\d{2} the human started \S+'s turn")


def run(*argv, stream=False):
    return sp.run([str(a) for a in argv], text=True, stdout=None if stream else sp.PIPE, stderr=sp.PIPE)


def turn(team):
    seen = json.loads((STATE / f"turns/{team}.json").read_text())
    return {k: seen.get(k) for k in KEEP if seen.get(k)}


def status(team):
    return json.loads(run("hergy", "status", team, "--json").stdout)


def log(team):
    return (STATE / f"turns/{team}.log").read_text(errors="replace").splitlines()


def halt(team, why):
    sys.exit(f"HALT {team}: {why}")


def recovery_since(team):
    record = json.loads((STATE / f"recovery/{team}.json").read_text())
    # The current writer still projects these top-level fields for older hergy versions.
    active = {name: member.get("phase") for name, member in (record.get("members") or {}).items()
              if member.get("phase") not in ("settled", "ended")}
    if active:
        halt(team, f"recovery in progress: {active}")
    return record.get("since")


def switch(team, working_ok, rollback):
    if rollback:
        for question in pending_questions(team, STATE.parent):
            waiting = question.get("waiting") or []
            if waiting and all(name.startswith("@") for name in waiting):
                print(
                    f"LATER {team}: {question['member']} has an unasked question "
                    f"(waiting: {', '.join(waiting)}). Run again after the question is asked."
                )
                return
    before = status(team)
    busy = [m["name"] for m in before["members"] if m["state"] == "working"]
    if busy and not working_ok:
        print(f"LATER {team}: working {busy}")
        return
    flags = ("--rollback",) if rollback else ()
    preview = run("python3", HERE / "switch_watcher.py", team, *flags)
    if preview.returncode:
        halt(team, preview.stderr.strip())
    base = Path(tempfile.gettempdir()) / f"hergy-members-{os.getpid()}-{team}.json"
    if run("python3", HERE / "members.py", "save", base, team).returncode:
        halt(team, "no baseline")
    held, lines = turn(team), len(log(team))
    since = recovery_since(team)
    applied = run("python3", HERE / "switch_watcher.py", team, "--apply", *flags, stream=rollback)
    if applied.returncode:
        halt(team, (applied.stdout or "") + applied.stderr)
    time.sleep(2)
    end = time.monotonic() + 8
    checked = lambda: [r for r in run("python3", HERE / "check_watchers.py").stdout.splitlines() if r.split()[1:2] == [team]]
    while not (rows := checked()) or not rows[0].startswith("ok"):
        if time.monotonic() > end:
            halt(team, f"watcher not confirmed: {rows}")
        time.sleep(0.5)
    if len(rows) != 1:
        halt(team, f"{len(rows)} watchers: {rows}")
    same = run("python3", HERE / "members.py", "compare", base, team)
    if same.returncode:
        halt(team, same.stdout + same.stderr)
    after = status(team)
    if not after.get("watching"):
        halt(team, f"status {after}")
    since_after = recovery_since(team)
    if since_after != since:
        halt(team, f"recovery since {since!r} -> {since_after!r}")
    new = [r for r in log(team)[lines:] if "Watching team" not in r and "members whose harness signals" not in r]
    now = turn(team)
    if now != held:
        halt(team, f"turn {held} -> {now} | {new}")
    other = [line for line in new if not TURN_STARTED.fullmatch(line)]
    started = len(new) - len(other)
    base.unlink()
    switched = applied.stdout.splitlines()[-1] if applied.stdout else team
    print(f"ok {switched} | members {len(after['members'])} same | holder {now.get('holder')} same | started lines {started} | other lines {other}", flush=True)


if __name__ == "__main__":
    args = sys.argv[1:]
    for name in [a for a in args if not a.startswith("--")]:
        switch(name, "--working-ok" in args, "--rollback" in args)
