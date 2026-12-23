"""Collect verdicts for the recovery checks on a dedicated Rex lab."""

import json
import subprocess as sp
import time
import uuid

from probe import read, wait
from team import MEMBERS, Team


QUIET_SECONDS = 75


class CheckFailed(RuntimeError):
    """The required experiment ran and observed a product behavior outside its limits."""


def quiet_snapshot(team, instance):
    processes = {member: team.record(member, "process") for member in MEMBERS}
    if not all(processes.values()):
        raise RuntimeError("could not observe both member processes")
    return {
        "instance": instance,
        "restarts": read(team.recovered).get("restarts", []),
        "restart_log": [line for line in team.watcher_log().splitlines() if " restarted in conversation " in line],
        "pids": {member: (process.get("foreground") or {}).get("pid") for member, process in processes.items()},
    }


def confirm_quiet(team, label, baseline):
    start = time.monotonic()
    polls = 0

    def same():
        nonlocal polls
        seen = quiet_snapshot(team, team.instance())
        polls += 1
        if seen != baseline:
            team.lab.evidence("normal-changed", {"stage": label, "before": baseline, "after": seen})
            raise CheckFailed(f"{label}: a PID, instance, restart record, or log entry changed")
        return time.monotonic() - start >= QUIET_SECONDS

    wait(QUIET_SECONDS + 8, same, f"{label}: observations did not cover the full quiet window")
    team.lab.evidence("normal-quiet", {"stage": label, "seconds": time.monotonic() - start,
                                     "polls": polls, "snapshot": baseline})


def normal(lab):
    if len(lab.meta["teams"]) != 1:
        raise RuntimeError("check normal requires one running lab team")
    team = Team(lab, lab.meta["teams"][0])
    initial = quiet_snapshot(team, team.instance())
    if not all(initial["pids"].values()) or initial["restarts"]:
        raise RuntimeError("check normal needs a fresh team with both harnesses running")
    team.restart_turns()
    confirm_quiet(team, "watcher restart", initial)
    records = dict(initial["pids"])
    for member in MEMBERS:
        lab.send(team.require_target(member), "/exit")

        def exited():
            nonlocal records
            process = team.record(member, "process")
            current = (process.get("foreground") or {}).get("pid")
            if process.get("last_exit") or (process.get("foreground") or {}).get("name") in ("zsh", "bash", "sh"):
                records[member] = current
                lab.evidence("normal-member-exited", {"member": member, "process": process})
                return True
            return False

        wait(25, exited, f"{member}: /exit did not leave an exited or shell-only pane")
    confirm_quiet(team, "member exits", {**initial, "pids": records})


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


def check(lab, mode, restart_server):
    try:
        if not lab.meta["source_recovery"]:
            raise RuntimeError("start the lab with a hergy source that records recovery")
        if mode == "normal":
            normal(lab)
        else:
            two_teams(lab, restart_server)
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
