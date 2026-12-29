#!/usr/bin/env python3
"""Build hergy and verify it on a dedicated local Rex server."""

import argparse
import contextlib
import fcntl
import json
import os
from pathlib import Path
import shutil
import shlex
import signal
import subprocess as sp
import sys
import uuid

sys.dont_write_bytecode = True

import member_tool
import no_status
from checks import check, check_result, prompt_receipt, recovery_graces, source_records_recovery
from probe import HERE, NAME, Probe, same_endpoint, wait, write_json
from team import MEMBERS, Team, validate_up_extra


CHECKS = """\
normal           The watcher leaves live and exited members alone, before and after
                 its own restart. Needs a fresh lab with one team; ends its members.
two-teams        Rex restores shells only. Four members each recover once into the same
                 conversation and get their held message. Needs up, then up --team second.
no-status        Claude Code is restored without a program status and recovers once.
                 Builds its own lab, so the lab name must be unused.
                 no-status-control in events.jsonl is a control whose verdict is fail.
codex-turn-done  A turn end from an unknown Codex conversation leaves the saved one chosen.
prompt-receipt   Check the prompt's Rex Lua ownership and receipt rules with fixture
                 responses. Starts and cleans up a fresh lab without agent teams.

normal and no-status take about 5 minutes. The verdict and exit code are pass 0,
fail 1, and unverified 2 when the environment kept the check from measuring.
"""


def git(source, *args):
    return sp.check_output(["git", "-C", str(source), *args], text=True).strip()


def name_arg(value):
    if not NAME.fullmatch(value) or value == "evidence":
        raise argparse.ArgumentTypeError("use 1 to 23 lowercase letters, digits, and hyphens")
    return value


def main_checkout():
    return Path(git(HERE, "rev-parse", "--path-format=absolute", "--git-common-dir")).parent


@contextlib.contextmanager
def lock(path):
    with path.open("a") as file:
        fcntl.flock(file, fcntl.LOCK_EX)
        yield


def witness(nonce):
    binary = shutil.which("hergy")
    values = {"pid": os.getpid(), "hergy": binary, "version": sp.check_output([binary, "--version"], text=True).strip(),
              "endpoint": os.environ.get("REX_SERVER"), "home": os.environ.get("HOME"),
              "cwd": str(Path.cwd()), "block": os.environ.get("REX_BLOCK"),
              "session": os.environ.get("REX_SESSION"),
              "clean": "GY_ACTOR" not in os.environ}
    print(f"REXLAB {nonce} " + json.dumps(values), flush=True)
    while True:
        signal.pause()


def launch_witness(lab):
    nonce = uuid.uuid4().hex
    argv = [sys.executable, str(HERE / "lab.py"), "_witness", nonce]
    session, block = lab.launch(f"rexlab-{lab.root.name}-doctor-{nonce[:8]}", argv)
    try:
        wait(12, lambda: witness_report(lab, (session, block), nonce), "no environment report in the lab block")
    except (OSError, ValueError, RuntimeError, sp.SubprocessError):
        lab.rex("kill", session, required=False)
        raise
    lab.meta.update(witness_session=session, witness_origin="new block", witness_nonce=nonce)
    lab.save()


def witness_pane(lab):
    sid = lab.meta["witness_session"]
    blocks = lab.session_blocks(sid)
    if len(blocks) != 1:
        raise RuntimeError("doctor session does not have exactly one block")
    return sid, blocks[0]["block_id"]


def witness_report(lab, pane, nonce):
    prefix = f"REXLAB {nonce} "
    capture = lab.screen(pane)
    line = next((line for line in capture.splitlines() if line.startswith(prefix)), None)
    if line:
        return json.loads(line.removeprefix(prefix))
    return None


def config_report(lab):
    result = lab.rex("config", "check", str(lab.config), "--json", required=False, save=True)
    if result.returncode not in (0, 1) or not result.stdout.strip():
        raise RuntimeError(f"rex config check exited {result.returncode}: {result.stderr.strip()}")
    parsed = json.loads(result.stdout)
    rules = {}
    for rule in parsed["resume_rules"]:
        sources = {rule["source"], *(change["source"] for change in rule.get("changes", []))}
        rules[rule["name"]] = sorted(sources)
    report = {"config": parsed["path"], "check_exit": result.returncode,
              "settings_incomplete": parsed["settings_incomplete"],
              "errors": sum(d["severity"] == "error" for d in parsed["diagnostics"]),
              "rules": rules,
              "from_hergy_lua": sorted(name for name, sources in rules.items()
                                      if any(Path(source.rsplit(":", 1)[0]).name == "hergy.lua" for source in sources))}
    return parsed, report


def install_rules(lab):
    def generation():
        return json.loads(lab.rex("api", "call", "server.status").stdout)["config"]["generation"]

    rules_file = lab.config.with_name("hergy.lua")
    for step, flags, delta, exists in (("dry", ("--dry",), 0, False),
                                       ("install", (), 1, True),
                                       ("reinstall", (), 0, True)):
        before = generation()
        pane = lab.launch("install-rex-verification", [str(lab.binary), "install", "rex", *flags, "--lang", "en"])
        try:
            result = wait(20, lambda: lab.record(pane, "process").get("last_exit"), "install rex did not exit")
            actual = (result["exit_code"], generation() - before, rules_file.is_file())
        finally:
            lab.evidence("install-rex-output", {"step": step, "output": lab.screen(pane)})
            lab.rex("kill", pane[0])
        lab.evidence("install-rex", {"step": step, "exit_code": actual[0], "generation_delta": actual[1],
                                     "rules_file_exists": actual[2]})
        if actual != (0, delta, exists):
            raise RuntimeError(f"install rex {step} did not produce the expected exit, generation, and rules file")


def doctor(lab, expect_version=None):
    status = lab.server_status()
    version = sp.check_output([lab.binary, "--version"], text=True).strip()
    expected = lab.meta.get("expected_version", lab.meta["version"])
    if expect_version is not None:
        if not expect_version or expect_version != version:
            raise RuntimeError(f"lab hergy reports {version!r}, expected {expect_version!r}")
        expected = expect_version
        # The existing witness printed its version when its block started.
        previous = lab.meta["witness_session"]
        launch_witness(lab)
        lab.rex("kill", previous)
    pane = witness_pane(lab)
    env = witness_report(lab, pane, lab.meta["witness_nonce"])
    if not env:
        raise RuntimeError("doctor block has no current environment report")
    fg = lab.record(pane, "process").get("foreground") or {}
    parsed, config = config_report(lab)
    checks = {
        "endpoint": same_endpoint(env.get("endpoint") or "", lab.endpoint) and
                    same_endpoint(status.get("endpoint", ""), lab.endpoint),
        "binary": env["hergy"] == str(lab.binary) and env["version"] == version == expected,
        "home": env["home"] == lab.meta["home"] == os.environ.get("HOME"),
        "dedicated_block": env["block"] == pane[1] and env["cwd"] == str(lab.proj) and env["clean"]
                           and env["pid"] == fg.get("pid"),
    }
    if not lab.installed_rules:
        rule = next((item["rule"] for item in parsed["resume_rules"] if item["name"] == "hergy-turns"), {})
        watcher_command = [str(lab.binary), "turns", {"match": "name"}]
        if "projects" in lab.meta or rule.get("dir") is None:
            keep = {"1": "keep", "values": 1}
            layout = rule.get("dir") is None and rule.get("flags") == {"-C": keep, "--lang": keep}
        else:
            watcher_command += ["-C", str(lab.proj), "--lang", "en"]
            layout = rule.get("dir") == str(lab.proj)
        checks["language_and_rules"] = rule.get("command") == watcher_command and rule.get("detect") is True and layout
    answers = {"checks": checks, "environment": env, "server": status, "rules_source": config,
               "witness_origin": lab.meta["witness_origin"], "expected_version": expected}
    lab.evidence("doctor", answers)
    failed = [key for key, passed in checks.items() if not passed]
    if failed:
        raise RuntimeError(f"doctor failed: {', '.join(failed)}")
    if expect_version is not None:
        lab.meta["expected_version"] = expected
        lab.save()
    return answers


@contextlib.contextmanager
def lab_capacity(lab):
    with lock(lab.root.parent / ".capacity.lock"):
        labs = [path for path in lab.root.parent.iterdir() if (path / "lab.json").is_file()]
        if len(labs) >= 2:
            raise RuntimeError("at most two labs can run side by side")
        yield


def begin(lab, source, team, claude_restore_fixture=False, installed_rules=False, project=None, extra=()):
    validate_up_extra(extra)
    if claude_restore_fixture and project is not None:
        raise RuntimeError("the Claude restore fixture requires the default lab project")
    if lab.meta:
        if installed_rules and not lab.installed_rules:
            raise RuntimeError("--installed-rules requires a new lab or one already using installed rules")
        if lab.installed_rules and not lab.meta["teams"]:
            raise RuntimeError("the initial installed-rules setup did not finish; run down first")
        if source is not None and Path(lab.meta["source"]) != source:
            raise RuntimeError("an existing lab uses its original source build")
        check_team_slot(lab, team)
    else:
        source = source or HERE.parent.parent
        commit = git(source, "rev-parse", "HEAD")
        if lab.log is None:
            lab.evidence_dir("up", commit)
        with lab_capacity(lab):
            lab.prepare(source, commit, installed_rules)
            lab.meta["source_recovery"] = source_records_recovery(source)
            lab.meta["recovery_graces_seconds"] = recovery_graces(source)
            lab.save()
            lab.evidence("recovery-graces", lab.meta["recovery_graces_seconds"])
            if claude_restore_fixture:
                no_status.prepare(lab, source)
        lab.start()
        if lab.installed_rules:
            install_rules(lab)
        launch_witness(lab)
    doctor(lab)
    chosen = add_team(lab, team, project)
    return start_team(chosen, lambda: chosen.up(extra))


def check_team_slot(lab, name):
    if name in lab.meta["teams"] or len(lab.meta["teams"]) >= 3:
        raise RuntimeError("choose a new team name; a lab holds at most three teams")


def add_team(lab, team, project):
    if project is not None:
        if "projects" not in lab.meta and not lab.installed_rules:
            raise RuntimeError("start a new lab to use named projects with project-aware Rex rules")
        lab.create_project(project)
        lab.meta.setdefault("projects", {})[team] = project
    lab.meta["teams"].append(team)
    lab.save()
    return Team(lab, team)


def forget_team(team):
    lab = team.lab
    lab.meta["teams"].remove(team.name)
    lab.meta.get("projects", {}).pop(team.name, None)
    lab.save()


def start_team(team, start):
    lab = team.lab
    try:
        sessions = start()
    except RuntimeError:
        if not team.registered.exists():
            forget_team(team)
        raise
    return {"lab": lab.root.name, "commit": lab.meta["commit"], "version": lab.meta["version"],
            "server_pid": lab.meta["pid"], "endpoint": lab.endpoint, "team": team.name,
            "sessions": sessions, "evidence": str(lab.log), "project": str(team.project)}


def member_up(caller, member, name, project, extra):
    lab = caller.lab
    validate_up_extra(extra)
    check_team_slot(lab, name)
    member_tool.identity(caller, member)
    doctor(lab)
    target = add_team(lab, name, project)
    target.configure()
    command = {}

    def start():
        command.update(member_tool.request(caller, member, target.up_args(extra), target=target))
        return target.finish_up(command)

    return {**start_team(target, start), "command": command}


def member_down(caller, member, name):
    lab = caller.lab
    if name == caller.name or name not in lab.meta["teams"]:
        raise RuntimeError("member-down requires another recorded lab team")
    target = Team(lab, name)
    result = member_tool.request(caller, member, ["down", name], target=target)
    if result["exit_code"] == 0:
        if target.registered.exists():
            raise RuntimeError(f"hergy down left the team registered: {name}")
        forget_team(target)
    return result


def restart_server(lab, no_resume):
    if lab.installed_rules and no_resume:
        raise RuntimeError("--no-resume cannot be used with an installed-rules lab")
    teams = [Team(lab, name) for name in lab.meta["teams"]]
    before = {team.name: team.instance() for team in teams} if lab.meta["source_recovery"] else {}
    old_pid = lab.meta["pid"]
    lab.stop()
    if not lab.installed_rules:
        lab.write_config(no_resume)
    lab.start()

    def restored_shell():
        pane = witness_pane(lab)
        process = lab.record(pane, "process")
        fg = process.get("foreground") or {}
        if (fg.get("name") in ("zsh", "bash", "sh", "fish", "dash") and
                (process.get("child") or {}).get("pid") == fg.get("pid") and fg.get("cwd") == str(lab.proj)):
            return pane, fg
        return None

    pane, shell = wait(20, restored_shell, "the doctor block did not restore to a lab shell")
    lab.evidence("witness-restored-shell", shell)
    nonce = uuid.uuid4().hex
    lab.send(pane, shlex.join([sys.executable, str(HERE / "lab.py"), "_witness", nonce]))
    lab.meta.update(witness_origin="restored login shell", witness_nonce=nonce)
    wait(12, lambda: witness_report(lab, pane, nonce), "no environment report from the restored login shell")
    lab.save()
    report = doctor(lab)
    restored = {team.name: team.instance(different=before[team.name]) for team in teams if team.name in before}
    result = {"old_pid": old_pid, "new_pid": lab.meta["pid"], "no_resume": no_resume,
              "prior_instances": before, "instances": restored, "doctor": report}
    lab.evidence("server-restarted", result)
    return result


def execute_in_pane(root, team, output, argv):
    lab = Probe(Path(root))
    lab.guard()
    if not os.environ.get("REX_BLOCK", "").startswith("block:") or team not in lab.meta["teams"] or Path.cwd() != lab.team_project(team):
        raise RuntimeError("run did not start in a dedicated lab block")
    path = Path(output)
    evidence = lab.root.parent / "evidence"
    if path.parent.parent != evidence:
        raise RuntimeError("run output is outside the evidence directory")
    out = sp.run(argv, text=True, capture_output=True)
    write_json(path, {"exit_code": out.returncode if out.returncode >= 0 else 128 - out.returncode,
                      "stdout": out.stdout, "stderr": out.stderr})


def parse():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--lab", type=name_arg, default="test", help="lab directory name (default: test)")
    cmds = parser.add_subparsers(dest="action", required=True)
    up = cmds.add_parser("up", help="build and start the team's real Rex environment")
    up.add_argument("--source", type=lambda s: Path(s).resolve(), help="hergy worktree to build")
    up.add_argument("--installed-rules", action="store_true", help="install Rex rules before starting a new lab team")
    up.add_argument("--team", type=name_arg, default="probe")
    up.add_argument("--project", type=name_arg, help="named lab project (default: p)")
    up.add_argument("extra", nargs=argparse.REMAINDER, help="extra hergy up arguments after --")
    diagnostic = cmds.add_parser("doctor", help="check the dedicated server and its execution environment")
    diagnostic.add_argument("--expect-version", metavar="VERSION",
                            help="verify and record the full hergy --version output after a binary replacement")
    tell = cmds.add_parser("tell", help="send and verify a message, reply, and completed turn",
                           epilog="For any other member or a worker: run -- hergy tell <name> <text> --team <team>")
    tell.add_argument("member", choices=MEMBERS)
    tell.add_argument("text")
    tell.add_argument("--team", type=name_arg)
    status = cmds.add_parser("status", help="read member, process, conversation, and recovery status",
                             epilog="A hired worker is not listed. Read rex_attempts in "
                                    "<lab>/state-hergy/hergy/teams/<team>.json for its session and block.")
    status.add_argument("--team", type=name_arg)
    capture = cmds.add_parser("capture", help="print the pane of a member, a hired worker, or the watcher",
                              epilog="The block is resolved from hergy's state, so no session or block ID is passed.")
    capture.add_argument("name", type=name_arg, help="member or worker short name, or turns for the watcher")
    capture.add_argument("--team", type=name_arg)
    cmds.add_parser("down", help="stop lab processes and keep evidence")
    run = cmds.add_parser("run", help="run a command in a dedicated team block")
    run.add_argument("--team", type=name_arg)
    run.add_argument("command", nargs=argparse.REMAINDER)
    member_run = cmds.add_parser("member-run", help="ask a member's lab tool to run one hergy command")
    member_run.add_argument("--team", type=name_arg)
    member_run.add_argument("member", choices=MEMBERS)
    member_run.add_argument("command", nargs=argparse.REMAINDER, help="hergy subcommand and arguments after --")
    member_up_cmd = cmds.add_parser("member-up", help="start a lab team from a registered member's pane")
    member_up_cmd.add_argument("--team", type=name_arg, help="team of the member executing up")
    member_up_cmd.add_argument("--project", type=name_arg, help="named lab project for the new team (default: p)")
    member_up_cmd.add_argument("member", choices=MEMBERS)
    member_up_cmd.add_argument("target", type=name_arg, help="new team name")
    member_up_cmd.add_argument("extra", nargs=argparse.REMAINDER, help="extra hergy up arguments after --")
    member_down_cmd = cmds.add_parser("member-down", help="stop a lab team from a registered member's pane")
    member_down_cmd.add_argument("--team", type=name_arg, help="team of the member executing down")
    member_down_cmd.add_argument("member", choices=MEMBERS)
    member_down_cmd.add_argument("target", type=name_arg, help="team to stop")
    observe = cmds.add_parser("observe", help="find a received message in the native conversation and read the watcher log")
    observe.add_argument("--team", type=name_arg)
    observe.add_argument("member", choices=MEMBERS)
    observe.add_argument("text", help="unique substring of a received message")
    observe.add_argument("--watcher-contains", help="wait for this substring in a watcher log line")
    observe.add_argument("--timeout", type=int, default=45, help="seconds to wait (default: 45)")
    server = cmds.add_parser("restart-server", help="restart the dedicated Rex server")
    server.add_argument("--no-resume", default="", metavar="CLAUDE,CODEX")
    turns = cmds.add_parser("restart-turns", help="replace the team's turn watcher")
    turns.add_argument("--team", type=name_arg)
    checks = cmds.add_parser("check", help="run one experiment and record its verdict",
                             formatter_class=argparse.RawDescriptionHelpFormatter, epilog=CHECKS)
    checks.add_argument("mode", choices=("normal", "two-teams", "no-status", "codex-turn-done", "prompt-receipt"),
                        help="no-status and prompt-receipt start a fresh lab")
    checks.add_argument("--source", type=lambda s: Path(s).resolve(), help="hergy worktree for a fresh lab check")
    args = parser.parse_args()
    if args.action == "up" and args.extra:
        if args.extra.pop(0) != "--":
            parser.error("extra hergy up arguments must follow --")
    if args.action == "check" and args.source is not None and args.mode not in ("no-status", "prompt-receipt"):
        parser.error("check --source is for no-status and prompt-receipt; otherwise pass it to up")
    return args


def main():
    args = parse()
    base = main_checkout() / ".local/rexlab"
    base.mkdir(mode=0o700, parents=True, exist_ok=True)
    root = base / args.lab
    if root.is_symlink():
        raise RuntimeError("lab directory cannot be a symlink")
    with lock(base / f".{args.lab}.lock"):
        lab = Probe(root)
        if args.action == "check" and args.mode == "no-status":
            source = args.source or HERE.parent.parent
            lab.evidence_dir("check-no-status", git(source, "rev-parse", "HEAD"))

            def exercise():
                if lab.meta or lab.root.exists():
                    raise RuntimeError("check no-status requires an unused lab")
                begin(lab, source, "probe", claude_restore_fixture=True)
                no_status.run(lab, restart_server)

            return check_result(lab, args.mode, exercise)
        if args.action == "check" and args.mode == "prompt-receipt":
            source = args.source or HERE.parent.parent
            commit = git(source, "rev-parse", "HEAD")
            lab.evidence_dir("check-prompt-receipt", commit)

            def exercise():
                if lab.root.exists():
                    raise RuntimeError("check prompt-receipt requires an unused lab")
                try:
                    with lab_capacity(lab):
                        lab.prepare(source, commit)
                    lab.start()
                    launch_witness(lab)
                    doctor(lab)
                    prompt_receipt(lab, witness_pane(lab), source)
                finally:
                    if lab.meta:
                        lab.cleanup()
                        print("remaining_processes: 0", file=sys.stderr)

            return check_result(lab, args.mode, exercise)
        if lab.meta:
            command = "check-" + args.mode if args.action == "check" else args.action
            lab.evidence_dir(command, lab.meta["commit"])
        elif args.action != "up":
            raise RuntimeError("lab does not exist; run up first")
        try:
            if args.action == "up":
                result = begin(lab, args.source, args.team, installed_rules=args.installed_rules,
                               project=args.project, extra=args.extra)
            elif args.action == "doctor":
                result = doctor(lab, args.expect_version)
            elif args.action == "down":
                lab.cleanup()
                result = {"lab": args.lab, "remaining_processes": 0, "evidence": str(lab.log)}
            elif args.action == "restart-server":
                no_resume = args.no_resume.split(",") if args.no_resume else []
                if not set(no_resume) <= set(MEMBERS):
                    raise RuntimeError("no-resume accepts claude and codex")
                result = restart_server(lab, no_resume)
            elif args.action == "check":
                return check(lab, args.mode, restart_server)
            else:
                team = args.team or lab.meta["teams"][0]
                if team not in lab.meta["teams"]:
                    raise RuntimeError(f"team is outside the lab: {team}")
                chosen = Team(lab, team)
                if args.action == "status":
                    result = chosen.status()
                elif args.action == "tell":
                    result = chosen.tell(args.member, args.text)
                elif args.action == "member-run":
                    result = member_tool.request(chosen, args.member, args.command)
                    print(json.dumps(result, ensure_ascii=False, indent=2))
                    return result["exit_code"]
                elif args.action == "member-up":
                    result = member_up(chosen, args.member, args.target, args.project, args.extra)
                elif args.action == "member-down":
                    result = member_down(chosen, args.member, args.target)
                    print(json.dumps(result, ensure_ascii=False, indent=2))
                    return result["exit_code"]
                elif args.action == "observe":
                    result = chosen.observe(args.member, args.text, args.watcher_contains, args.timeout)
                elif args.action == "capture":
                    sys.stdout.write(chosen.capture(args.name))
                    return 0
                elif args.action == "restart-turns":
                    result = chosen.restart_turns()
                else:
                    argv = args.command[1:] if args.command[:1] == ["--"] else args.command
                    result = chosen.run(argv)
                    sys.stdout.write(result["stdout"])
                    sys.stderr.write(result["stderr"])
                    return result["exit_code"]
            print(json.dumps(result, ensure_ascii=False, indent=2))
        except Exception as err:
            lab.evidence("error", str(err))
            raise


if __name__ == "__main__":
    try:
        if sys.argv[1:2] == ["_witness"]:
            witness(sys.argv[2])
        elif sys.argv[1:2] == ["_member-mcp"]:
            member_tool.serve(*sys.argv[2:])
        elif sys.argv[1:2] == ["_run"]:
            execute_in_pane(sys.argv[2], sys.argv[3], sys.argv[4], sys.argv[5:])
        else:
            sys.exit(main())
    except (OSError, RuntimeError, ValueError, KeyError, sp.SubprocessError) as err:
        sys.exit(f"rexlab: {err}")
