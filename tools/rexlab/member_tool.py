"""Expose one controller-approved hergy invocation to a Rex lab member."""

import json
import os
from pathlib import Path
import re
import subprocess as sp
import sys
import threading
import uuid

from probe import COMMAND_DIR_FLAGS, Probe, blocked_option, read, same_endpoint, wait, write_json
from team import MEMBERS, Team, validate_up_extra


COMMANDS = ("status", "tell", "link", "unlink", "transcript")
LIFECYCLE_TIMEOUT = 180
REQUEST_TIMEOUT = 75


def validate(argv):
    if not argv or argv[0] not in COMMANDS:
        raise RuntimeError("member-run accepts hergy " + ", ".join(COMMANDS))
    if flag := blocked_option(argv[1:], COMMAND_DIR_FLAGS | {"lang"}):
        raise RuntimeError(f"member-run argument is controlled by the lab: {flag}")


def lifecycle_target(team, argv):
    if len(argv) < 2 or argv[0] not in ("up", "down"):
        return None
    name = argv[1]
    if name == team.name or name not in team.lab.meta["teams"]:
        raise RuntimeError("member lifecycle command requires another recorded lab team")
    if argv[0] == "up":
        validate_up_extra(argv[2:])
    elif len(argv) != 2:
        raise RuntimeError("member-down accepts only the target team name")
    return Team(team.lab, name)


def paths(lab, ticket):
    if not isinstance(ticket, str) or re.fullmatch(r"[0-9a-f]{32}", ticket) is None:
        raise RuntimeError("invalid rexlab request ID")
    base = lab.root / "requests"
    return base / f"{ticket}.json", base / f"{ticket}.result"


def identity(team, member):
    registered = read(team.registered)
    target = team.target(member, registered)
    generation = registered.get("generation")
    attempt = registered.get("rex_attempts", {}).get(f"{team.name}-{member}", {}).get("id")
    if not target or not generation or not attempt or registered.get("reserved"):
        raise RuntimeError(f"{team.name}/{member}: no active registered attempt")
    return {"session": target[0], "block": target[1], "generation": generation, "attempt": attempt}


def request(team, member, argv, *, target=None):
    if target is None:
        validate(argv)
    else:
        lifecycle_target(team, argv)
    caller = identity(team, member)
    ticket = uuid.uuid4().hex
    pending, outcome = paths(team.lab, ticket)
    pending.parent.mkdir(mode=0o700, exist_ok=True)
    write_json(pending, {"team": team.name, "member": member, "caller": caller, "argv": argv})

    def observed():
        result = read(outcome)
        if result:
            return result
        team.check_tool_prompt(member)
        return None

    result = None
    try:
        team.hergy("tell", member, f"Use only the rexlab MCP tool named hergy. Call it once with request ID {ticket}. "
                                  "Then briefly report the tool result.", "--team", team.name)
        failure = f"{team.name}/{member}: no command result from the registered pane"
        if target is None:
            result = wait(REQUEST_TIMEOUT, observed, failure)
        elif argv[0] == "up":
            result = target.wait_up(observed, REQUEST_TIMEOUT + LIFECYCLE_TIMEOUT, failure)
        else:
            result = wait(REQUEST_TIMEOUT + LIFECYCLE_TIMEOUT, observed, failure)
        team.lab.evidence("member-run", {"team": team.name, "member": member, "argv": argv, **result})
        return result
    finally:
        pending.unlink(missing_ok=True)
        if result is not None:
            outcome.unlink(missing_ok=True)


def from_pane(lab, caller):
    if (os.environ.get("REX_BLOCK") != caller["block"] or
            not same_endpoint(os.environ.get("REX_SERVER", ""), lab.endpoint)):
        return False
    process = lab.record((caller["session"], caller["block"]), "process")
    candidates = {(process.get(key) or {}).get("pid") for key in ("child", "foreground")}
    processes = lab.processes()
    pid = os.getpid()
    while pid in processes and pid > 1:
        if pid in candidates:
            return True
        pid = processes[pid][0]
    return False


def execute(lab, team, member, arguments):
    if set(arguments) != {"request_id"} or member not in MEMBERS:
        raise RuntimeError("expected only request_id")
    pending, outcome = paths(lab, arguments["request_id"])
    job = read(pending)
    if job.get("team") != team.name or job.get("member") != member:
        raise RuntimeError("request is absent or belongs to another member")
    caller = identity(team, member)
    if caller != job["caller"] or not from_pane(lab, caller) or identity(team, member) != caller:
        raise RuntimeError("tool is not running in the request's registered Rex pane")
    argv = job["argv"]
    target = lifecycle_target(team, argv)
    if target is None:
        validate(argv)
    # Only one tool call can claim the controller's request.
    pending.unlink()
    if target is None:
        return run_command(team, caller, argv, outcome, 35)
    # Acknowledge immediately so the model's MCP deadline cannot cancel hergy.
    command_team = target if argv[0] == "up" else team
    threading.Thread(target=run_command, args=(command_team, caller, argv, outcome, LIFECYCLE_TIMEOUT)).start()
    return {"status": "accepted", "command": argv[0], "team": target.name}


def run_command(team, caller, argv, outcome, timeout):
    lab = team.lab
    env = lab.env()
    env.update(REX_BLOCK=caller["block"], REX_SESSION=caller["session"])
    try:
        out = sp.run(team.command(*argv), env=env, cwd=team.project, text=True, capture_output=True, timeout=timeout)
        result = {"exit_code": out.returncode if out.returncode >= 0 else 128 - out.returncode,
                  "stdout": out.stdout, "stderr": out.stderr}
    except sp.TimeoutExpired:
        result = {"exit_code": 124, "stdout": "", "stderr": "lab hergy command timed out"}
    except OSError as err:
        result = {"exit_code": 1, "stdout": "", "stderr": str(err)}
    result.update(caller=caller, hergy=str(lab.binary), state=str(lab.state), project=str(team.project))
    write_json(outcome, result)
    return result


def serve(root, name, member):
    tool = {
        "name": "hergy",
        "description": "Run the single lab hergy command selected by the controller for this request ID.",
        "inputSchema": {
            "type": "object", "properties": {"request_id": {"type": "string"}},
            "required": ["request_id"], "additionalProperties": False,
        },
    }
    for line in sys.stdin:
        message = json.loads(line)
        if "id" not in message:
            continue
        method = message["method"]
        params = message.get("params", {})
        reply = {"jsonrpc": "2.0", "id": message["id"]}
        if method == "initialize":
            reply["result"] = {"protocolVersion": params["protocolVersion"], "capabilities": {"tools": {}},
                               "serverInfo": {"name": "rexlab", "version": "1"}}
        elif method == "tools/list":
            reply["result"] = {"tools": [tool]}
        elif method == "tools/call":
            try:
                if params["name"] != tool["name"]:
                    raise RuntimeError("unknown rexlab tool")
                lab = Probe(Path(root))
                result = execute(lab, Team(lab, name), member, params.get("arguments", {}))
                reply["result"] = {"content": [{"type": "text", "text": json.dumps(result)}]}
            except (KeyError, OSError, RuntimeError, ValueError, sp.SubprocessError) as err:
                reply["result"] = {"content": [{"type": "text", "text": str(err)}], "isError": True}
        elif method == "ping":
            reply["result"] = {}
        else:
            reply["error"] = {"code": -32601, "message": "Method not found"}
        print(json.dumps(reply), flush=True)
