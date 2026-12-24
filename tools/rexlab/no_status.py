"""Verify recovery of a running Claude Code with no Rex program status."""

from pathlib import Path
import re
import shutil
import subprocess as sp
import sys
import time
import uuid

from checks import CheckFailed, recovery_graces
from probe import HERE, cwd_matches, process_identity, read, rows, wait, write_json
from team import Team, session_messages


GRACES = ("QuietTerminal", "RestingGrace", "ReportGrace")
FIXTURE = HERE / "testdata/claude-restore"
FAULTS = {"delayed-osc": ("2.25", "2.45"), "csi-first": (".14", "0")}
MEMBER = "claude"


def prepare(lab, source):
    durations = recovery_graces(source, GRACES)
    lab.meta["no_status_graces_seconds"] = durations
    lab.save()
    lab.evidence("no-status-graces", durations)
    if durations is None:
        raise RuntimeError("no-status recovery durations could not be read from the target source")
    actual = shutil.which("claude", path=lab.meta["path"])
    if not actual or not actual.startswith("/"):
        raise RuntimeError("the original Claude Code must be on PATH as an absolute path")
    write_json(lab.root / "claude-fixture.json", {
        "Claude": actual, "Python": sys.executable, "Relay": str(FIXTURE / "relay.py"),
    })
    sp.run(["go", "build", "-o", str(lab.root / "bin/claude"), str(FIXTURE / "main.go")],
           cwd=source, check=True, timeout=60)
    lab.evidence("no-status-fixture", {"claude": str(Path(actual).resolve()), "faults": FAULTS})


def terminal_replies(path):
    events = {}
    for event in rows(path):
        events.setdefault(event["event"], event)
    names = ("pids", "osc-query", "osc-reply-seen", "osc-reply-forward",
             "da1-query", "da1-reply-seen", "da1-reply-forward")
    if all(name in events for name in names):
        return {name: events[name]["mono"] for name in names[1:]}, events["pids"]["data"]
    return None


def observe_fault(team, mode, target, trace, timeout):
    lab = team.lab
    times, pids = wait(timeout, lambda: terminal_replies(trace),
                       f"{mode}: Claude did not produce both terminal replies through the restore relay")
    osc = times["osc-reply-forward"]
    da = times["da1-reply-forward"]
    elapsed = osc - times["osc-query"]
    relative_order = ("osc-first" if osc < da else "csi-first") if osc != da else "simultaneous"
    causal = all(times[query] <= times[seen] <= times[forward] for query, seen, forward in (
        ("osc-query", "osc-reply-seen", "osc-reply-forward"),
        ("da1-query", "da1-reply-seen", "da1-reply-forward"),
    ))
    lab.evidence("no-status-terminal-replies", {"mode": mode, "order": relative_order,
                 "osc_delay_ns": elapsed, "monotonic_ns": times, "trace": str(trace)})
    expected_order = "osc-first" if mode == "delayed-osc" else "csi-first"
    if not causal or relative_order != expected_order or (mode == "delayed-osc" and elapsed <= 2_000_000_000):
        raise RuntimeError(f"{mode}: terminal replies did not arrive in the required order and time")

    def prompt_visible():
        tail = "\n".join(lab.screen(target).splitlines()[-15:])
        return re.search(r"^\s*❯[ \u00a0]", tail, re.M)

    wait(timeout, prompt_visible, f"{mode}: no Claude prompt after the native Rex restore")
    process = lab.record(target, "process")
    wrapper = process.get("foreground") or {}
    child, relay = pids["claude"], pids["relay"]
    processes = lab.processes()
    alive = (wrapper.get("name") == MEMBER and wrapper.get("cwd") == str(lab.proj)
             and process_identity(wrapper["pid"]) is not None
             and wrapper.get("path") == str(lab.root / "bin/claude")
             and processes.get(relay, (None,))[0] == wrapper["pid"]
             and processes.get(child, (None,))[0] == relay
             and process_identity(child) is not None and cwd_matches(child, lab.proj))
    program = lab.record(target, "program_status")
    lab.evidence("no-status-restored-live", {"mode": mode, "block": target[1], "process": process,
                 "relay_pids": pids, "claude_alive": alive, "prompt_visible": True, "program_status": program})
    if not alive or program.get("records") != [] or team.target(MEMBER) != target:
        raise RuntimeError(f"{mode}: did not observe living Claude in its restored block with zero records")


def snapshot(team, label, prior_restarts):
    record = read(team.recovered)
    attempt = team.attempt(MEMBER)
    # Restart history can be reset when the watcher observes a new Rex instance.
    restarts = [row for row in record.get("restarts", [])
                if row["member"] == label and row not in prior_restarts]
    return {"block": attempt.get("block_id"), "session": attempt.get("session_id"),
            "phase": record.get("members", {}).get(label, {}), "restarts": restarts}


def require_recovered(original, after):
    if not after["block"]:
        raise CheckFailed("Claude Code has no current block")
    if after["block"] == original["block"]:
        raise CheckFailed("Claude Code remained in its original block")
    if after["session"] != original["session"]:
        raise CheckFailed(f"conversation changed from {original['session']} to {after['session']}")
    restarts = after["restarts"]
    if len(restarts) != 1 or restarts[0]["try"] != 1 or restarts[0]["session"] != original["session"]:
        raise CheckFailed(f"expected one restart into the same conversation, saw {restarts}")
    if after["phase"].get("phase") != "settled":
        raise CheckFailed(f"replacement did not settle: {after['phase']}")


def measure(team, mode, durations, restart_server):
    lab = team.lab
    timeout = durations["ReportGrace"]
    value = "MEMORY_" + uuid.uuid4().hex
    seed = team.await_tell(*team.queue_tell(
        MEMBER, f"Remember the new value {value} for my next request. Reply SAVED only. Do not use tools."),
        timeout=timeout, turn_timeout=timeout)
    if seed["reply"].strip() != "SAVED":
        raise RuntimeError(f"{mode}: Claude did not acknowledge the value before restart")

    session, target = team.session(MEMBER), team.require_target(MEMBER)
    label = f"{team.name}-{MEMBER}"
    original = {"session": session, "block": target[1]}
    prior_restarts = read(team.recovered).get("restarts", [])
    osc, da = FAULTS[mode]
    trace = lab.log / f"{mode}-relay.jsonl"
    marker = lab.root / "claude-restore.json"
    write_json(marker, {"Session": session, "Block": target[1], "Trace": str(trace), "OSC": osc, "DA": da})
    started = time.monotonic()
    try:
        restart_server(lab, [])
        observe_fault(team, mode, target, trace, timeout)
    finally:
        marker.unlink(missing_ok=True)

    request = "REQUEST_" + uuid.uuid4().hex
    job = team.queue_tell(MEMBER, f"{request}. What new value did I ask you to remember? "
                                  "Reply with only that exact value. Do not use tools.")
    if "the message is held" not in job[-1]:
        if team.target(MEMBER) != target or lab.record(target, "program_status").get("records") != []:
            raise RuntimeError(f"{mode}: lost the zero-record precondition before tell was held")
        raise CheckFailed(f"{mode}: tell sent to the original block with zero records was not held")
    before = snapshot(team, label, prior_restarts)
    if before["block"] != target[1] or before["session"] != session or before["restarts"]:
        raise RuntimeError(f"{mode}: could not record the original member before replacement")
    try:
        require_recovered(original, before)
    except CheckFailed as err:
        lab.evidence("no-status-control", {"mode": mode, "verdict": "fail", "reason": str(err),
                     "original": original, "observation_before_replacement": before})
    else:
        raise RuntimeError(f"{mode}: negative control did not fail")

    def observe_recovery():
        current = snapshot(team, label, prior_restarts)
        if len(current["restarts"]) > 1:
            require_recovered(original, current)
        if current["block"] != target[1] and current["phase"].get("phase") == "settled":
            return current
        return None

    budget = sum(durations.values())
    try:
        wait(max(0, budget - (time.monotonic() - started)), observe_recovery,
             f"{mode}: no recovery within {budget} seconds of restarting Rex")
    except CheckFailed:
        raise
    except RuntimeError as err:
        observed = snapshot(team, label, prior_restarts)
        lab.evidence("no-status-timeout", {"mode": mode, "seconds": budget, "observation": observed})
        try:
            require_recovered(original, observed)
        except CheckFailed as missing:
            raise CheckFailed(f"{err}: {missing}") from err
        raise CheckFailed(str(err)) from err

    try:
        result = team.await_tell(*job, timeout=timeout, turn_timeout=timeout, signal_source=MEMBER)
    except RuntimeError as err:
        raise CheckFailed(str(err)) from err
    after = snapshot(team, label, prior_restarts)
    require_recovered(original, after)
    archive = job[2]
    count = session_messages(archive, MEMBER).count(("user", result["delivered"]))
    if count != 1 or result["reply"].strip() != value:
        raise CheckFailed(f"{mode}: expected one delivery and recall of the original value; saw {count} deliveries")
    lab.evidence("no-status-recovered", {"mode": mode, "before": before, "after": after,
                 "seconds_since_restart": time.monotonic() - started, "held_tell": result, "remembered": value})


def run(lab, restart_server):
    team = Team(lab, lab.meta["teams"][0])
    durations = lab.meta["no_status_graces_seconds"]
    for mode in FAULTS:
        measure(team, mode, durations, restart_server)
