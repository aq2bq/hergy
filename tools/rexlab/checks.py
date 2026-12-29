"""Collect verdicts for the recovery checks on a dedicated Rex lab."""

import json
import posixpath
import re
import stat
import subprocess as sp
import sys
import time
import uuid
from pathlib import Path

from probe import HERE, read, wait
from team import MEMBERS, Team, watcher_events


RECOVERY_GRACE_PATHS = (
    "internal/recovery/recovery.go",
    "internal/ops/internal/recovery/step.go",
)
RECOVERY_RECORD_PATHS = (
    "internal/recovery/statefile/store.go",
    "internal/ops/internal/recovery/store.go",
)
GRACES = ("QuietTerminal", "RestingGrace", "ShellGrace")
SECONDS_PER_UNIT = {"Second": 1, "Minute": 60, "Hour": 3600}
LIVE_MARGIN = 40
EXIT_MARGIN = 45


class CheckFailed(RuntimeError):
    """The required experiment ran and observed a product behavior outside its limits."""


def source_records_recovery(source):
    # Look for the persisted record that the lab reads. The watcher can move independently.
    return any((source / path).is_file() for path in RECOVERY_RECORD_PATHS)


def recovery_graces(source, names=GRACES):
    path = next((source / path for path in RECOVERY_GRACE_PATHS if (source / path).is_file()), None)
    if path is None:
        return None
    try:
        text = path.read_text(encoding="utf-8")
    except (OSError, UnicodeError):
        return None
    durations = {}
    for name in names:
        matches = re.findall(
            rf"(?m)^\s*(?:const[ \t]+)?{name}[ \t]*=[ \t]*(?:([0-9]+)[ \t]*\*[ \t]*)?"
            r"time\.(Second|Minute|Hour)[ \t]*(?://[^\n]*)?$", text,
        )
        if len(matches) != 1:
            return None
        count, unit = matches[0]
        durations[name] = int(count or "1") * SECONDS_PER_UNIT[unit]
    return durations


def quiet_snapshot(team):
    processes = {member: team.record(member, "process") for member in MEMBERS}
    if not all(processes.values()):
        raise RuntimeError("could not observe both member processes")

    def current_record():
        record = read(team.recovered)
        return record if record.get("instance_id") and record.get("generation") else None

    record = wait(30, current_record, f"{team.name}: missing watcher recovery record")
    phases = {member: record.get("members", {}).get(f"{team.name}-{member}", {}).get("phase") for member in MEMBERS}
    if not all(phases.values()):
        raise RuntimeError("could not observe both member recovery phases")
    return {
        "instance": record["instance_id"],
        "generation": record["generation"],
        "since": record.get("since"),
        "restarts": record.get("restarts", []),
        "restart_log": [line for line in watcher_events(team.watcher_log()) if " restarted in conversation " in line],
        "pids": {member: (process.get("foreground") or {}).get("pid") for member, process in processes.items()},
        "phases": phases,
    }


def verify_quiet(team, label, baseline, seen):
    changed = {key: {"before": value, "after": seen[key]} for key, value in baseline.items()
               if key != "phases" and seen[key] != value}
    active = {member: phase for member, phase in seen["phases"].items() if phase not in ("settled", "ended")}
    if changed or active:
        team.lab.evidence("normal-changed", {"stage": label, "changed": changed, "unexpected_phases": active,
                                             "before": baseline, "after": seen})
        details = []
        if changed:
            details.append("changed " + ", ".join(changed))
        if active:
            details.append("unexpected phases " + ", ".join(f"{m}={p}" for m, p in active.items()))
        raise CheckFailed(f"{label}: " + ". ".join(details))


def tty_atimes(pids):
    if not all(pids.values()):
        raise RuntimeError("cannot read tty access times without both member PIDs")
    output = sp.check_output(
        ["/bin/ps", "-p", ",".join(map(str, pids.values())), "-o", "pid=,tty="], text=True,
    )
    ttys = dict(line.split() for line in output.splitlines() if line.strip())
    atimes = {}
    for member, pid in pids.items():
        tty = ttys.get(str(pid), "")
        if re.fullmatch(r"s[0-9]+", tty):
            tty = "tty" + tty
        if not tty or tty in ("?", "??") or posixpath.normpath(tty) != tty or tty.startswith(("/", ".")):
            raise RuntimeError(f"{member}: no usable tty for PID {pid}")
        device = (Path("/dev") / tty).stat()
        if not stat.S_ISCHR(device.st_mode) or not device.st_atime_ns:
            raise RuntimeError(f"{member}: tty has no usable last access time")
        atimes[member] = device.st_atime_ns
    return atimes


def confirm_quiet(team, label, baseline, seconds, from_tty=False):
    start = time.monotonic()
    polls = 0
    latest_atimes = {}

    def same():
        nonlocal polls, latest_atimes
        seen = quiet_snapshot(team)
        polls += 1
        verify_quiet(team, label, baseline, seen)
        if not from_tty:
            return time.monotonic() - start >= seconds
        atimes = tty_atimes(seen["pids"])
        if atimes != latest_atimes:
            latest_atimes = atimes
            team.lab.evidence("normal-tty-atime", {"stage": label, "atime_ns": atimes})
        return time.time_ns() >= max(atimes.values()) + seconds * 1_000_000_000

    # Allow one more observation window for tty activity, with a finite limit.
    limit = seconds * (2 if from_tty else 1) + 8
    failure = (f"{label}: the ttys did not stay quiet for {seconds} seconds"
               if from_tty else f"{label}: observations did not cover the full quiet window")
    wait(limit, same, failure)
    team.lab.evidence("normal-quiet", {"stage": label, "seconds": time.monotonic() - start,
                                     "required_seconds": seconds, "tty_atime_ns": latest_atimes,
                                     "polls": polls, "snapshot": baseline})


def normal(lab):
    if len(lab.meta["teams"]) != 1:
        raise RuntimeError("check normal requires one running lab team")
    durations = lab.meta.get("recovery_graces_seconds")
    if not durations or not all(name in durations for name in GRACES):
        raise RuntimeError("recovery durations could not be read from the source at up")
    team = Team(lab, lab.meta["teams"][0])
    initial = quiet_snapshot(team)
    if not all(initial["pids"].values()) or initial["restarts"]:
        raise RuntimeError("check normal needs a fresh team with both harnesses running")
    verify_quiet(team, "before watcher restart", initial, initial)
    team.restart_turns()
    live_seconds = durations["QuietTerminal"] + durations["RestingGrace"] + LIVE_MARGIN
    confirm_quiet(team, "watcher restart", initial, live_seconds, from_tty=True)
    records = dict(initial["pids"])
    for member in MEMBERS:
        lab.send(team.require_target(member), "/exit")

        def exited():
            process = team.record(member, "process")
            current = (process.get("foreground") or {}).get("pid")
            if process.get("last_exit") or (process.get("foreground") or {}).get("name") in ("zsh", "bash", "sh"):
                records[member] = current
                lab.evidence("normal-member-exited", {"member": member, "process": process})
                return True
            return False

        wait(25, exited, f"{member}: /exit did not leave an exited or shell-only pane")
    confirm_quiet(team, "member exits", {**initial, "pids": records}, durations["ShellGrace"] + EXIT_MARGIN)


def recovery_snapshot(teams):
    paths = [team.recovered for team in teams]
    first = [path.read_bytes() for path in paths]
    if first != [path.read_bytes() for path in paths]:
        return None
    return {team.name: json.loads(data) for team, data in zip(teams, first, strict=True)}


def same_session(team, member, expected):
    actual = team.session(member)
    if actual != expected:
        raise CheckFailed(f"{team.name}/{member}: conversation changed from {expected} to {actual}")


def two_teams(lab, restart_server):
    if len(lab.meta["teams"]) != 2:
        raise RuntimeError("check two-teams requires two running teams in one lab")
    teams = [Team(lab, name) for name in lab.meta["teams"]]
    members = [(team, member) for team in teams for member in MEMBERS]
    expected = {(team.name, member): team.session(member) for team, member in members}
    initial = {team.name: read(team.recovered).get("restarts", []) for team in teams}
    restart_server(lab, list(MEMBERS))
    jobs = []
    for team, member in members:
        process = team.record(member, "process")
        foreground = process.get("foreground") or {}
        if foreground.get("name") not in ("zsh", "bash", "sh", "fish", "dash"):
            raise RuntimeError(f"{team.name}/{member}: Rex did not restore a shell-only pane")
        lab.evidence("two-teams-shell", {"team": team.name, "member": member, "process": process})
        marker = "REXLAB_RECOVERED_" + uuid.uuid4().hex[:8].upper()
        job = team.queue_tell(member, f"Reply with {marker} only. Do not use tools.")
        if "the message is held" not in job[-1]:
            raise RuntimeError(f"{team.name}/{member}: tell did not exercise the held-message path")
        jobs.append((team, job, marker))

    previous = None
    active_seen = set()

    def recovered():
        nonlocal previous
        snapshot = recovery_snapshot(teams)
        if snapshot is None:
            return None
        active = sorted(member for doc in snapshot.values() for member, phase in doc.get("members", {}).items()
                        if phase.get("phase") == "restarting")
        if snapshot != previous:
            lab.evidence("two-teams-recovery", {"active": active, "records": snapshot})
            previous = snapshot
        if len(active) > 1:
            raise CheckFailed(f"simultaneous restart claims: {', '.join(active)}")
        active_seen.update(active)
        for team in teams:
            doc = snapshot[team.name]
            alternatives = doc.get("members", {})
            for member in MEMBERS:
                label = f"{team.name}-{member}"
                phase = alternatives.get(label, {})
                if phase.get("phase") == "needs-person":
                    raise CheckFailed(f"{label}: recovery needs a person ({phase.get('reason')})")
            restarts = doc.get("restarts", [])[len(initial[team.name]):]
            for member in MEMBERS:
                label = f"{team.name}-{member}"
                if sum(row["member"] == label for row in restarts) > 1:
                    raise CheckFailed(f"{label}: more than one restart was recorded")
        return snapshot if all(
            doc.get("members", {}).get(f"{team.name}-{member}", {}).get("phase") == "settled" and
            sum(row["member"] == f"{team.name}-{member}" for row in doc.get("restarts", [])[len(initial[team.name]):]) == 1
            for team, member in members for doc in (snapshot[team.name],)
        ) else None

    try:
        wait(115, recovered, "the four shell-only panes did not settle after one restart each")
    except CheckFailed:
        raise
    except RuntimeError as err:
        raise CheckFailed(str(err)) from err
    for team, member in members:
        same_session(team, member, expected[team.name, member])
    missing = {f"{team.name}-{member}" for team, member in members} - active_seen
    if missing:
        raise RuntimeError(f"polling missed some active restart claims: {', '.join(sorted(missing))}")
    for team, job, marker in jobs:
        try:
            result = team.await_tell(*job)
        except RuntimeError as err:
            raise CheckFailed(f"{team.name}/{job[0]}: {err}") from err
        if result["reply"].strip() != marker:
            raise CheckFailed(f"{team.name}/{job[0]}: reply did not match the requested marker")


def codex_turn_done(lab):
    team = Team(lab, lab.meta["teams"][0])
    member = "codex"
    marker = "REXLAB_CODEX_TURN_DONE"
    reply = team.await_tell(*team.queue_tell(member, f"Reply with {marker} only. Do not use tools."),
                            signal_source="codex")
    if reply["reply"].strip() != marker:
        raise CheckFailed("the normal Codex turn did not return the requested reply")

    session = team.session(member)

    def records():
        data = team.record(member, "program_resume_records")
        if "records" not in data:
            raise RuntimeError("Rex did not return resume records")
        return data["records"]

    def chosen():
        return next((row["command"] for row in records() if row.get("chosen")), None)

    try:
        command = wait(10, chosen, "the normal Codex turn did not publish a chosen resume record")
    except RuntimeError as err:
        raise CheckFailed(str(err)) from err
    if len(command) < 3 or Path(command[0]).name != "codex" or command[1:3] != ["resume", session]:
        raise CheckFailed("the chosen Rex conversation does not match the normal Codex turn")
    lab.evidence("codex-turn-done-normal", {"session": session, "chosen": command, "turn": reply["watcher_turn"]})

    attempt = team.attempt(member)
    generation = read(team.registered)["generation"]
    missing = str(uuid.uuid4())
    env = lab.env()
    store = Path(env.get("CODEX_HOME") or Path(env["HOME"]) / ".codex") / "sessions"
    if not store.is_dir() or next(store.rglob(f"rollout-*-{missing}.jsonl"), None):
        raise RuntimeError("could not establish that the synthetic thread is absent")
    resume_records = records()
    log_at = len(team.watcher_log())
    payload = json.dumps({"type": "agent-turn-complete", "thread-id": missing,
                          "last-assistant-message": "REXLAB_INTERNAL_THREAD"})
    result = team.run(["env", f"REX_BLOCK={attempt['block_id']}",
                       f"HERGY_REX_GENERATION={generation}", f"HERGY_REX_ATTEMPT={attempt['id']}",
                       "hergy", "turn-done", team.name, member, payload])
    if result["exit_code"] != 0:
        raise CheckFailed("the synthetic Codex notify returned an error")

    signal_dir = lab.state / "turns" / (team.name + ".signals")
    until = time.monotonic() + 6
    while True:
        turns = team.watcher_log()[log_at:]
        pending = any(read(path).get("member") == member for path in signal_dir.glob("*.json"))
        ended = re.search(r"\bcodex (?:-> the human:|answered the human and stopped)", turns)
        unchanged = {"registration": team.attempt(member) == attempt,
                     "rex_records": records() == resume_records,
                     "turn": not (pending or ended)}
        if not all(unchanged.values()) or time.monotonic() >= until:
            break
        time.sleep(.2)
    lab.evidence("codex-turn-done-missing", {"injected": missing, "unchanged": unchanged})
    if not all(unchanged.values()):
        raise CheckFailed(f"an absent Codex thread changed state: {unchanged}")


def prompt_receipt(lab, pane, source):
    go = (source / "internal/rexclient/prompt.go").read_text(encoding="utf-8")
    _, found, tail = go.partition("const rexPrompt = `")
    prompt, closed, _ = tail.partition("`")
    if not found or not closed or not prompt.strip():
        raise RuntimeError("could not read the rexPrompt Lua constant")
    fixture = (HERE / "testdata/prompt-receipt.lua").read_text(encoding="utf-8")
    script = fixture.replace("-- INSERT_REX_PROMPT", prompt, 1)
    sid, bid = pane
    output = lab.rex("do", "-s", sid, "-b", bid, "--fail-fast", "-e", script, save=True)
    rows = [line for line in output.stdout.splitlines() if line.startswith("prompt-receipt ")]
    if not rows:
        raise RuntimeError("the Rex Lua fixture returned no receipt results")
    print(*rows, sep="\n", file=sys.stderr)
    failed = [line for line in rows if line.startswith("prompt-receipt fail ")]
    if failed:
        raise CheckFailed("\n".join(failed))


def check(lab, mode, restart_server):
    def exercise():
        if mode == "codex-turn-done":
            codex_turn_done(lab)
            return
        if not lab.meta["source_recovery"]:
            raise RuntimeError("start the lab with a hergy source that records recovery")
        if mode == "normal":
            normal(lab)
        else:
            two_teams(lab, restart_server)

    return check_result(lab, mode, exercise)


def check_result(lab, mode, exercise):
    try:
        exercise()
    except CheckFailed as err:
        verdict, code, reason = "fail", 1, str(err)
    except (KeyError, OSError, RuntimeError, ValueError, sp.SubprocessError) as err:
        verdict, code, reason = "unverified", 2, str(err)
    else:
        verdict, code, reason = "pass", 0, None
    result = {"check": mode, "verdict": verdict, "reason": reason, "evidence": str(lab.log)}
    lab.evidence("verdict", result)
    print(json.dumps(result, ensure_ascii=False, indent=2))
    return code
