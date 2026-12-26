"""Run real hergy teams and check their saved conversations."""

import json
import os
from pathlib import Path
import re
import sys
import uuid
import subprocess as sp

from probe import ACCOUNT, COMMAND_DIR_FLAGS, HERE, SAFE_ENV, blocked_option, process_identity, read, rows, wait


MEMBERS = ("claude", "codex")
MODELS = {"claude": "claude-haiku-5-5", "codex": "gpt-6-luna"}
READY = "REXLAB_READY"
# These commands select team instances by name alone and refuse -C.
NO_DIRECTORY = ("link", "unlink", "transcript")
CLEANUP_LINE = re.compile(r"^\d{2}:\d{2}:\d{2} staffing: pane cleanup ")


def validate_up_extra(extra):
    controlled = COMMAND_DIR_FLAGS | {"as", "host", "dry", "dry-run", "json", "lang"}
    if blocked := blocked_option(extra, controlled):
        raise RuntimeError(f"up argument is controlled by the lab: {blocked}")


def watcher_events(log):
    # A quoted cleanup error can contain text that looks like a turn event.
    return (line for line in log.splitlines() if not CLEANUP_LINE.match(line))


def text_of(content):
    if isinstance(content, str):
        return content
    return "\n".join(part["text"] for part in (content or [])
                     if isinstance(part, dict) and part.get("type") in ("text", "input_text", "output_text")
                     and isinstance(part.get("text"), str))


def session_messages(path, member):
    messages = []
    for line in rows(path):
        if member == "claude" and line.get("type") in ("user", "assistant"):
            if line.get("isMeta") or line.get("isSidechain"):
                continue
            messages.append((line["type"], text_of(line.get("message", {}).get("content"))))
        if member == "codex" and line.get("type") == "response_item":
            item = line.get("payload", {})
            if item.get("type") == "message" and item.get("role") in ("user", "assistant"):
                messages.append((item["role"], text_of(item.get("content"))))
    return [(role, text) for role, text in messages if text]


class Team:
    def __init__(self, lab, name):
        self.lab = lab
        self.name = name
        self.project = lab.team_project(name)
        self.registered = lab.state / f"teams/{name}.json"
        self.recovered = lab.state / f"recovery/{name}.json"
        self.turns_log = lab.state / f"turns/{name}.log"

    def attempt(self, member):
        return read(self.registered).get("rex_attempts", {}).get(f"{self.name}-{member}", {})

    def target(self, member, state=None):
        if state is None:
            state = read(self.registered)
        sid = state.get("workspace", {}).get("id", "")
        bid = state.get("rex_attempts", {}).get(f"{self.name}-{member}", {}).get("block_id", "")
        return (sid, bid) if sid.startswith("session:") and bid.startswith("block:") else None

    def require_target(self, member):
        target = self.target(member)
        if target is None:
            raise RuntimeError(f"{self.name}/{member}: no current Rex block in hergy state")
        return target

    def screen(self, member):
        return self.lab.screen(self.require_target(member))

    def capture(self, name):
        """Reads the pane of a member, a hired worker, or the watcher ("turns") by name."""
        if name == "turns":
            found = self.watcher_block()
            if found is None:
                raise RuntimeError(f"{self.name}: no running watcher block")
            target = found[0]
        else:
            target = self.require_target(name)
        sid, bid = target
        out = self.lab.rex("capture", "-s", sid, "-b", bid, "--format", "text", "--trim", "--unwrap")
        return out.stdout

    def record(self, member, method):
        return self.lab.record(self.require_target(member), method)

    def session(self, member):
        value = wait(30, lambda: self.attempt(member).get("session_id"),
                     f"{self.name}/{member}: no recorded session")
        if not re.fullmatch(r"[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}", value):
            raise RuntimeError(f"{self.name}/{member}: unexpected session identifier")
        return value

    def instance(self, different=None):
        def stored():
            value = read(self.recovered).get("instance_id")
            return value if value and value != different else None

        return wait(30, stored, f"{self.name}: watcher did not record the Rex instance")

    def watcher_log(self):
        try:
            return self.turns_log.read_text()
        except FileNotFoundError:
            return ""

    def configure(self):
        data = self.project / ".hergy"
        (data / "roles").mkdir(parents=True, exist_ok=True)
        (data / "roles/member.md").write_text(
            f"# Lab member\nFor your first turn, reply with {READY} only. "
            "For subsequent turns, follow the prompt. Use the rexlab hergy tool only when the prompt "
            "provides a rexlab request ID. Otherwise do not use tools for lab messages.\n"
        )
        profiles = {
            "claude": {"kind": "claude",
                       "args": ["--model", MODELS["claude"], "--no-chrome", "--strict-mcp-config"]},
            "codex": {"kind": "codex", "args": [
                "--model", MODELS["codex"], "--no-daemon",
                "-c", "tui.notifications=false", "-c", "check_for_update_on_startup=false",
                "-c", "mcp_servers={}",
                "-c", "projects={" + json.dumps(str(self.project)) + '={trust_level="trusted"}}',
            ]},
        }

        def tool_args(member):
            return [str(HERE / "lab.py"), "_member-mcp", str(self.lab.root), self.name, member]

        claude_mcp = {"command": sys.executable, "args": tool_args("claude")}
        profiles["claude"]["args"] += [
            "--mcp-config", json.dumps({"mcpServers": {"rexlab": claude_mcp}}),
            "--allowed-tools", "mcp__rexlab__hergy",
        ]
        profiles["codex"]["args"] += [
            "-c", "mcp_servers.rexlab.command=" + json.dumps(sys.executable),
            "-c", "mcp_servers.rexlab.args=" + json.dumps(tool_args("codex")),
            "-c", "mcp_servers.rexlab.env_vars=" + json.dumps([*SAFE_ENV, "REX_BLOCK", "REX_SERVER", "REXLAB_ROOT"]),
            "-c", 'mcp_servers.rexlab.tools.hergy.approval_mode="approve"',
        ]
        directory = data / "teams" / self.name
        directory.mkdir(parents=True, exist_ok=True)
        # Profile names are shared by the project.
        project_profiles = data / "profiles.yaml"
        catalog = read(project_profiles) or {"version": 1, "profiles": {}}
        for member, profile in profiles.items():
            catalog["profiles"][f"{self.name}-{member}"] = profile
        project_profiles.write_text(json.dumps(catalog))
        (directory / "team.yaml").write_text(json.dumps({
            "version": 1, "description": "Dedicated Rex lab team",
            "members": [{"name": member, "role": "member", "profile": f"{self.name}-{member}"} for member in MEMBERS],
            "turns": [edge for member in MEMBERS for edge in (f"human -> {member}", f"{member} -> human")],
            "workers": [{"from": "codex", "purpose": "resume trust verification", "profile": f"{self.name}-codex"}],
        }))

    def prepared(self, member):
        target = self.target(member)
        if not target:
            return
        status = self.lab.record(target, "program_status").get("records", [])
        if any(row.get("state") in ("idle", "done", "working") for row in status):
            return
        screen = self.lab.screen(target)
        body = "\n".join(screen.splitlines()[-22:])
        if re.search(r"(?im)^\s*(?:✘\s*)?(?:not logged in|authentication failed|sign in to continue)|oauth error", body):
            raise RuntimeError(f"{member} needs authentication in the normal agent environment:\n{ACCOUNT.sub('[account]', body)}")
        if member == "claude" and "Allow external CLAUDE.md file imports?" in body:
            if re.search(r"❯\s*(?:\d+\.\s*)?No\b", body):
                self.lab.key(target, "enter")
            else:
                raise RuntimeError(f"cannot identify the safe import choice:\n{ACCOUNT.sub('[account]', body)}")
        elif member == "claude" and "Trust this folder?" in body and "Yes, I trust this folder" in body:
            self.accept(target, rf"❯\s*(?:\d+\.\s*)?Yes, I trust this folder", body)
        elif member == "codex" and re.search(r"trust (?:the contents of|this) (?:directory|folder|project)", body, re.I):
            self.accept(target, r"(?im)[›❯]\s*(?:\d+\.\s*)?(?:yes|trust)\b", body)
        elif re.search(r"(?:Would you like to proceed\?|Enable Chrome|Select an authentication method|"
                       r"enter/esc continue|enter to confirm|"
                       r"model is no longer available|is no longer available\s*\n.*Codex)", body, re.I | re.S):
            raise RuntimeError(f"unexpected {member} prompt:\n{ACCOUNT.sub('[account]', body)}")

    def check_tool_prompt(self, member):
        body = "\n".join(self.screen(member).splitlines()[-20:])
        if re.search(r"not logged in|authentication failed|sign in to continue|oauth error|"
                     r"Would you like to (?:proceed|run the following)|Allow (?:this|the following) tool|"
                     r"Do you want to (?:proceed|allow)|enter to confirm", body, re.I):
            raise RuntimeError(f"unexpected {member} prompt:\n{ACCOUNT.sub('[account]', body)}")

    def accept(self, target, selected, body):
        def chosen():
            return re.search(selected, self.lab.screen(target))

        for last in (False, False, True):
            if re.search(selected, body):
                break
            # A key sent while the prompt is still starting has no effect.
            self.lab.key(target, "down")
            try:
                wait(2, chosen, lambda: "could not select known trust choice:\n" +
                     ACCOUNT.sub("[account]", self.lab.screen(target)))
                break
            except RuntimeError:
                if last:
                    raise
        self.lab.key(target, "enter")

    def up(self, extra=()):
        self.configure()
        control = self.lab.launch(f"rexlab-{self.name}-up", self.command(*self.up_args(extra)), self.project)
        try:
            def result():
                exit_status = self.lab.record(control, "process").get("last_exit")
                if exit_status:
                    return {**exit_status, "stdout": self.lab.screen(control), "stderr": ""}

            return self.finish_up(self.wait_up(result, 78, "hergy up did not finish"))
        finally:
            self.lab.evidence("up-controller", self.lab.screen(control))
            self.lab.close(control)

    def up_args(self, extra):
        return ["up", self.name, "--timeout", "40000", *extra]

    def wait_up(self, result, timeout, failure):
        def started():
            for member in MEMBERS:
                self.prepared(member)
            return result()

        return wait(timeout, started, failure)

    def finish_up(self, result):
        output = result["stdout"] + result["stderr"]
        self.lab.evidence("team-up", {"team": self.name, "exit": result, "output": output})
        if result["exit_code"] != 0:
            panes = {member: self.screen(member) for member in MEMBERS if self.target(member)}
            self.lab.evidence("failed-start-screens", panes)
            for member, capture in panes.items():
                output += f"\n{member} terminal:\n" + "\n".join(capture.splitlines()[-24:])
            raise RuntimeError(f"hergy up exited {result['exit_code']}:\n{ACCOUNT.sub('[account]', output)}")
        sessions = {}
        for member in MEMBERS:
            sessions[member] = self.session(member)
            archive = self.archive(member, sessions[member])
            wait(45, lambda: any(role == "assistant" and READY in text
                                 for role, text in session_messages(archive, member)),
                 lambda: f"{member} did not reply to the bootstrap:\n{ACCOUNT.sub('[account]', self.screen(member))}")
            wait(25, lambda: self.status_ready(member), f"{member} is not ready after the bootstrap")
        watcher = wait(15, self.watcher, "turn watcher did not come up")
        baseline = self.instance() if self.lab.meta["source_recovery"] else self.lab.server_status().get("instance_id")
        if not baseline:
            raise RuntimeError("Rex did not report its initial instance")
        self.lab.evidence("baseline", {"team": self.name, "sessions": sessions, "watcher": watcher,
                                       "instance": baseline,
                                       "instance_source": "watcher" if self.lab.meta["source_recovery"] else "server"})
        return sessions

    def command(self, *args):
        directory = [] if args[0] in NO_DIRECTORY else ["-C", str(self.project)]
        return [str(self.lab.binary), *args, *directory, "--lang", "en"]

    def hergy(self, *args):
        self.lab.guard()
        out = sp.run(self.command(*args), env=self.lab.env(), cwd=self.project, text=True,
                     capture_output=True, timeout=35)
        self.lab.evidence("hergy", {"args": args, "rc": out.returncode, "out": out.stdout, "err": out.stderr})
        if out.returncode:
            raise RuntimeError(f"hergy {args[0]} exited {out.returncode}: {out.stderr.strip()}")
        return out.stdout

    def watcher_block(self):
        sid = self.require_target(MEMBERS[0])[0]
        candidates = [block["block_id"] for block in self.lab.session_blocks(sid)
                      if block.get("label") == f"{self.name}-turns"]
        for bid in candidates:
            target = sid, bid
            fg = self.lab.record(target, "process").get("foreground") or {}
            if fg.get("path") == str(self.lab.binary) or fg.get("argv0") == str(self.lab.binary):
                return target, fg
        return None

    def watcher(self):
        observed = self.watcher_block()
        return observed[1] if observed else None

    def restart_turns(self):
        prior = self.watcher_block()
        if prior is None:
            raise RuntimeError(f"{self.name}: no running watcher to restart")
        block, old = prior
        pid = old["pid"]
        started = process_identity(pid)
        if started is None:
            raise RuntimeError("watcher exited before restart")
        log_at = len(self.watcher_log())
        self.lab.close(block)
        wait(15, lambda: process_identity(pid) != started, "the old watcher did not exit")
        next_block = self.lab.run_block(block[0], f"{self.name}-turns", self.command("turns", self.name), self.project)
        def ready():
            found = self.watcher_block()
            if found and found[0] == next_block and any(
                "Watching team " in line for line in watcher_events(self.watcher_log()[log_at:])
            ):
                return found[1]
            return None

        new = wait(20, ready, lambda: f"the new watcher did not start:\n{self.lab.screen(next_block)}")
        result = {"team": self.name, "old_pid": pid, "new_pid": new["pid"],
                  "log": self.watcher_log()[log_at:]}
        if self.lab.meta["source_recovery"]:
            result["instance"] = self.instance()
        self.lab.evidence("watcher-restarted", result)
        return result

    def run(self, argv):
        if not argv:
            raise RuntimeError("run requires a command after --")
        path = self.lab.log / ("run-" + uuid.uuid4().hex + ".json")
        runner = [sys.executable, str(HERE / "lab.py"), "_run", str(self.lab.root), self.name, str(path), *argv]
        target = self.lab.run_block(self.require_target(MEMBERS[0])[0], f"{self.name}-command", runner, self.project)
        try:
            result = wait(90, lambda: read(path),
                          lambda: f"the lab command did not report an exit:\n{self.lab.screen(target)}")
            self.lab.evidence("run", {"block": target[1], "argv": argv, **result})
            return result
        finally:
            self.lab.close(target)

    def status_ready(self, member):
        return any(row["state"] in ("idle", "done") for row in self.record(member, "program_status").get("records", []))

    def status(self):
        details = {}
        for member in MEMBERS:
            target = self.require_target(member)
            details[member] = {"block": target[1], "session": self.session(member),
                               "process": self.lab.record(target, "process"),
                               "program_status": self.lab.record(target, "program_status").get("records", [])}
        snapshot = {"team": self.name, "members": details, "watcher": self.watcher(),
                    "recovery": read(self.recovered), "status": json.loads(self.hergy("status", self.name, "--json"))}
        self.lab.evidence("status", snapshot)
        return snapshot

    def archive(self, member, session):
        env = self.lab.env()
        home = Path(env["HOME"])
        if member == "claude":
            store = Path(env.get("CLAUDE_CONFIG_DIR") or home / ".claude") / "projects"
            slug = re.sub(r"[^a-zA-Z0-9]", "-", str(self.project))
            candidates = lambda: [store / slug / f"{session}.jsonl"]
        else:
            store = Path(env.get("CODEX_HOME") or home / ".codex") / "sessions"
            candidates = lambda: store.glob(f"????/??/??/rollout-*-{session}.jsonl")

        def find():
            return next((path for path in candidates()
                         if path.is_file() and not path.is_symlink() and path.resolve().is_relative_to(store.resolve())), None)

        return wait(30, find, f"{member}'s recorded session has no native transcript")

    def observe(self, member, text, watcher_text, timeout):
        archive = self.archive(member, self.session(member))

        def seen():
            conversation = [body for role, body in session_messages(archive, member)
                            if role == "user" and text in body]
            watcher = [line for line in watcher_events(self.watcher_log())
                       if watcher_text is None or watcher_text in line]
            if conversation and (watcher_text is None or watcher):
                return {"team": self.name, "member": member, "conversation": conversation, "watcher": watcher}
            return None

        result = wait(timeout, seen, f"{self.name}/{member}: expected conversation or watcher text was not found")
        self.lab.evidence("observe", result)
        return result

    def queue_tell(self, member, text):
        archive = self.archive(member, self.session(member))
        before = len(session_messages(archive, member))
        log_at = len(self.watcher_log())
        receipt = self.hergy("tell", member, text, "--team", self.name)
        return member, text, archive, before, log_at, receipt

    def tell(self, member, text):
        return self.await_tell(*self.queue_tell(member, text))

    def await_tell(self, member, text, archive, before, log_at, receipt, *, timeout=65, turn_timeout=22, signal_source=None):
        delivered = "From the human: " + text

        def conversation():
            messages = session_messages(archive, member)[before:]
            matches = [i for i, item in enumerate(messages) if item == ("user", delivered)]
            if len(matches) > 1:
                raise RuntimeError(f"{member}: delivered tell appeared {len(matches)} times")
            if not matches:
                return None
            answer = next((body for role, body in messages[matches[0] + 1:] if role == "assistant"), None)
            return answer if answer and self.status_ready(member) else None

        answer = wait(timeout, conversation, lambda: f"{member}: tell or reply missing:\n{ACCOUNT.sub('[account]', self.screen(member))}")

        def ended():
            return next((line for line in watcher_events(self.watcher_log()[log_at:])
                         if re.search(rf"\b{re.escape(member)} (?:-> the human:|answered the human and stopped)", line)
                         and (signal_source is None or f"[signal: {signal_source}]" in line)), None)

        turn = wait(turn_timeout, ended, lambda: f"{member}: watcher did not record the turn ending:\n{self.watcher_log()[log_at:]}")
        if not conversation():
            raise RuntimeError(f"{member}: reply was no longer visible at turn completion")
        result = {"team": self.name, "member": member, "delivered": delivered, "count": 1,
                  "reply": answer, "watcher_turn": turn, "receipt": receipt.strip()}
        self.lab.evidence("tell", result)
        return result
