#!/usr/bin/env python3
"""Build hergy and verify it on a dedicated local Rex server."""

import argparse
import contextlib
import fcntl
import json
import os
from pathlib import Path
import re
import shutil
import signal
import subprocess as sp
import sys

sys.dont_write_bytecode = True

from probe import HERE, Probe, same_endpoint, wait
from team import MEMBERS, Team


def git(source, *args):
    return sp.check_output(["git", "-C", str(source), *args], text=True).strip()


def name_arg(value):
    if not re.fullmatch(r"[a-z][a-z0-9-]{0,22}", value) or value == "evidence":
        raise argparse.ArgumentTypeError("use 1 to 23 lowercase letters, digits, and hyphens")
    return value


def main_checkout():
    return Path(git(HERE, "rev-parse", "--path-format=absolute", "--git-common-dir")).parent


@contextlib.contextmanager
def lock(path):
    with path.open("a") as file:
        fcntl.flock(file, fcntl.LOCK_EX)
        yield


def witness():
    binary = shutil.which("hergy")
    values = {"hergy": binary, "version": sp.check_output([binary, "--version"], text=True).strip(),
              "endpoint": os.environ.get("REX_SERVER"), "home": os.environ.get("HOME"),
              "cwd": str(Path.cwd()), "block": os.environ.get("REX_BLOCK"),
              "session": os.environ.get("REX_SESSION"),
              "clean": "GY_ACTOR" not in os.environ}
    print("REXLAB " + json.dumps(values), flush=True)
    while True:
        signal.pause()


def launch_witness(lab):
    session, block = lab.launch(f"rexlab-{lab.root.name}-doctor", [sys.executable, str(HERE / "lab.py"), "_witness"])
    lab.meta["witness_session"] = session
    lab.save()
    wait(12, lambda: "REXLAB " in lab.screen((session, block)), "no environment report in the lab block")


def doctor(lab):
    status = lab.server_status()
    sid = lab.meta["witness_session"]
    view = json.loads(lab.rex("api", "call", "-s", sid, "session.view").stdout)
    windows = view.get("windows", [])
    blocks = [block["block_id"] for window in windows for layer in window.get("layers", [])
              for block in layer.get("blocks", [])]
    if len(blocks) != 1:
        raise RuntimeError("doctor session does not have exactly one block")
    pane = sid, blocks[0]
    capture = lab.screen(pane)
    line = next((line for line in capture.splitlines() if line.startswith("REXLAB ")), None)
    if line is None:
        raise RuntimeError("doctor block has no environment report")
    env = json.loads(line.removeprefix("REXLAB "))
    version = sp.check_output([lab.binary, "--version"], text=True).strip()
    cfg = lab.rex("config", "check", str(lab.config), "--json", save=True)
    parsed = json.loads(cfg.stdout)
    rule = next((item["rule"] for item in parsed.get("resume_rules", [])
                 if item["name"] == "hergy-turns"), {})
    watcher_command = [str(lab.binary), "turns", {"match": "name"}, "-C", str(lab.proj), "--lang", "en"]
    checks = {
        "endpoint": same_endpoint(env.get("endpoint") or "", lab.endpoint) and
                    same_endpoint(status.get("endpoint", ""), lab.endpoint),
        "binary": env["hergy"] == str(lab.binary) and env["version"] == version == lab.meta["version"],
        "language_and_rules": rule.get("command") == watcher_command and rule.get("detect") is True
                              and rule.get("dir") == str(lab.proj),
        "home": env["home"] == lab.meta["home"] == os.environ.get("HOME"),
        "dedicated_block": env["block"] == pane[1] and env["cwd"] == str(lab.proj) and env["clean"],
    }
    answers = {"checks": checks, "environment": env, "server": status}
    lab.evidence("doctor", answers)
    failed = [key for key, passed in checks.items() if not passed]
    if failed:
        raise RuntimeError(f"doctor failed: {', '.join(failed)}")
    return answers


def begin(lab, source, team):
    if lab.meta:
        if source is not None and Path(lab.meta["source"]) != source:
            raise RuntimeError("an existing lab uses its original source build")
        if team in lab.meta["teams"] or len(lab.meta["teams"]) >= 2:
            raise RuntimeError("choose a new team name; a lab holds at most two teams")
    else:
        source = source or HERE.parent.parent
        commit = git(source, "rev-parse", "HEAD")
        lab.evidence_dir("up", commit)
        with lock(lab.root.parent / ".capacity.lock"):
            labs = [path for path in lab.root.parent.iterdir() if (path / "lab.json").is_file()]
            if len(labs) >= 2:
                raise RuntimeError("at most two labs can run side by side")
            lab.prepare(source, commit)
            lab.meta["source_recovery"] = (source / "internal/ops/turn_recovery.go").is_file()
            lab.save()
        lab.start()
        launch_witness(lab)
    doctor(lab)
    lab.meta["teams"].append(team)
    lab.save()
    sessions = Team(lab, team).up()
    return {"lab": lab.root.name, "commit": lab.meta["commit"], "version": lab.meta["version"],
            "server_pid": lab.meta["pid"], "endpoint": lab.endpoint, "team": team,
            "sessions": sessions, "evidence": str(lab.log)}


def parse():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--lab", type=name_arg, default="test", help="lab directory name (default: test)")
    cmds = parser.add_subparsers(dest="action", required=True)
    up = cmds.add_parser("up", help="build and start the team's real Rex environment")
    up.add_argument("--source", type=lambda s: Path(s).resolve(), help="hergy worktree to build")
    up.add_argument("--team", type=name_arg, default="probe")
    cmds.add_parser("doctor", help="check the dedicated server and its execution environment")
    tell = cmds.add_parser("tell", help="send and verify a message, reply, and completed turn")
    tell.add_argument("member", choices=MEMBERS)
    tell.add_argument("text")
    tell.add_argument("--team", type=name_arg)
    status = cmds.add_parser("status", help="read member, process, conversation, and recovery status")
    status.add_argument("--team", type=name_arg)
    cmds.add_parser("down", help="stop lab processes and keep evidence")
    return parser.parse_args()


def main():
    args = parse()
    base = main_checkout() / ".local/rexlab"
    base.mkdir(mode=0o700, parents=True, exist_ok=True)
    root = base / args.lab
    if root.is_symlink():
        raise RuntimeError("lab directory cannot be a symlink")
    with lock(base / f".{args.lab}.lock"):
        lab = Probe(root)
        if lab.meta:
            lab.evidence_dir(args.action, lab.meta["commit"])
        elif args.action != "up":
            raise RuntimeError("lab does not exist; run up first")
        try:
            if args.action == "up":
                result = begin(lab, args.source, args.team)
            elif args.action == "doctor":
                result = doctor(lab)
            elif args.action == "down":
                lab.cleanup()
                result = {"lab": args.lab, "remaining_processes": 0, "evidence": str(lab.log)}
            else:
                team = args.team or lab.meta["teams"][0]
                if team not in lab.meta["teams"]:
                    raise RuntimeError(f"team is outside the lab: {team}")
                chosen = Team(lab, team)
                result = chosen.status() if args.action == "status" else chosen.tell(args.member, args.text)
            print(json.dumps(result, ensure_ascii=False, indent=2))
        except Exception as err:
            lab.evidence("error", str(err))
            raise


if __name__ == "__main__":
    try:
        if sys.argv[1:] == ["_witness"]:
            witness()
        else:
            main()
    except (OSError, RuntimeError, ValueError, KeyError, sp.SubprocessError) as err:
        sys.exit(f"rexlab: {err}")
