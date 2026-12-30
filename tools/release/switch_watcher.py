"""Restart one team's turn watcher with the installed hergy. Members are not touched.

switch_watcher.py <team>          show what would happen
switch_watcher.py <team> --apply  do it
switch_watcher.py <team> --rollback [--apply]  list unasked questions before a downgrade
"""

import json
import os
import shlex
import signal
import subprocess as sp
import sys
import time

from turn_rollback import show_pending_questions

SHELLS = ("zsh", "bash", "sh", "fish")


def out(*argv):
    return sp.check_output(argv, text=True)


def rex(*argv):
    return json.loads(out("rex", *argv))


def process(pane):
    return rex("block", "call", "-s", pane[0], "-b", pane[1], "process")


def wait(condition, failure, seconds=15):
    end = time.monotonic() + seconds
    while time.monotonic() < end:
        value = condition()
        if value:
            return value
        time.sleep(0.1)
    sys.exit(f"stopped: {failure}")


def blocks(session):
    for window in rex("api", "call", "-s", session, "session.view").get("windows", []):
        for layer in window.get("layers", []):
            yield from layer.get("blocks", [])


def find(team):
    label, panes = f"{team}-turns", []
    for session in rex("list", "--json")["sessions"]:
        sid = session["session_id"]
        panes.extend((sid, block["block_id"]) for block in blocks(sid) if block.get("label") == label)
    if len(panes) != 1:
        sys.exit(f"stopped: {len(panes)} panes are labelled {label}")
    return panes[0]


def running(pane, pid=None):
    try:
        seen = process(pane)
    except sp.CalledProcessError as err:
        try:
            present = any(block["block_id"] == pane[1] for block in blocks(pane[0]))
        except (sp.CalledProcessError, ValueError) as lookup:
            sys.exit(f"stopped: could not read the watcher process ({err}) or locate its pane ({lookup})")
        if not present:
            sys.exit("stopped: the watcher exited immediately and Rex closed its pane")
        sys.exit(f"stopped: could not read the watcher process in pane {pane[1]}: {err}")

    if exited := seen.get("last_exit"):
        code = exited.get("exit_code")
        reason = f"exit {code}" if code is not None else json.dumps(exited)
        try:
            screen = out("rex", "capture", "-s", pane[0], "-b", pane[1], "--trim")
            tail = "\n".join(screen.rstrip().splitlines()[-12:]) or "the watcher screen was empty"
        except (sp.CalledProcessError, OSError, UnicodeError):
            tail = "could not read the watcher screen"
        sys.exit(f"stopped: the watcher exited immediately ({reason}) in pane {pane[1]}\n{tail}")
    fg = seen.get("foreground") or {}
    return fg if fg.get("name") == "hergy" and fg.get("pid") != pid else None


def main():
    team, apply = sys.argv[1], "--apply" in sys.argv[2:]
    pane = find(team)
    seen = process(pane)
    old = seen.get("foreground") or {}
    argv = shlex.split(out("ps", "-o", "command=", "-p", str(old["pid"]))) if old.get("name") == "hergy" else []
    if argv[1:4] != ["turns", team, "-C"] or len(argv) not in (5, 7) or argv[5:6] not in ([], ["--lang"]):
        sys.exit(f"stopped: the pane does not run this team's watcher: {argv or old.get('name')}")
    rollback = "--rollback" in sys.argv[2:]
    if rollback and not apply:
        show_pending_questions(team)
    command = ["hergy", *argv[1:]]
    in_place = (seen.get("child") or {}).get("name") in SHELLS
    print(f"{team}: pid {old['pid']},", "restart in the same pane" if in_place else "close the pane and open a new one", "|", shlex.join(command))
    if not apply:
        return
    begin = time.monotonic()
    if in_place:
        os.kill(old["pid"], signal.SIGINT)
        wait(lambda: (process(pane).get("foreground") or {}).get("name") in SHELLS, "the pane did not return to its shell")
        if rollback:
            show_pending_questions(team)
        out("rex", "block", "send", "-s", pane[0], "-b", pane[1], shlex.join(command))
        out("rex", "send-key", "-s", pane[0], "-b", pane[1], "enter")
    else:
        out("rex", "block", "close", "-s", pane[0], pane[1])
        if rollback:
            show_pending_questions(team)
        placed = rex("run", "-s", pane[0], "-c", argv[4], "--label", f"{team}-turns",
                     "--focus=false", "--shell=none", "--json", "--", *command)
        pane = pane[0], placed["block_ids"][0]
    new = wait(lambda: running(pane, old["pid"]), "the watcher did not start")
    gap = time.monotonic() - begin
    time.sleep(1)
    if not running(pane):
        sys.exit("stopped: the watcher ended right after it started")
    print(f"{team}: pid {old['pid']} -> {new['pid']}, {gap:.2f}s without a watcher")


if __name__ == "__main__":
    main()
