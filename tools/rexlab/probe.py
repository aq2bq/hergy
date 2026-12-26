"""Dedicated Rex process, socket, and terminal operations for rexlab."""

import datetime
import json
import os
from pathlib import Path
import re
import shlex
import shutil
import signal
import socket
import stat
import subprocess as sp
import sys
import time
from urllib.parse import unquote


HERE = Path(__file__).resolve().parent
SAFE_ENV = ("HOME", "PATH", "USER", "LOGNAME", "LANG", "LC_ALL", "SHELL",
            "XDG_DATA_HOME", "XDG_CACHE_HOME", "CODEX_HOME", "CLAUDE_CONFIG_DIR")
NAME = re.compile(r"[a-z][a-z0-9-]{0,22}")
COMMAND_DIR_FLAGS = {"C", "dir"}
ACCOUNT = re.compile(r"[\w.+-]+@[\w.-]+\.[a-zA-Z]{2,}")


def blocked_option(argv, names):
    # hergy strips every leading dash and accepts joined values.
    return next((arg for arg in argv if arg == "--" or
                 (arg.startswith("-") and arg.lstrip("-").partition("=")[0] in names)), None)


def read(path):
    try:
        return json.loads(path.read_text())
    except FileNotFoundError:
        return {}


def rows(path):
    try:
        lines = path.read_text().splitlines(keepends=True)
    except FileNotFoundError:
        return []
    return [json.loads(line) for line in lines if line.endswith("\n")]


def wait(seconds, condition, failure):
    until = time.monotonic() + seconds
    while time.monotonic() < until:
        value = condition()
        if value:
            return value
        time.sleep(.2)
    raise RuntimeError(failure() if callable(failure) else failure)


def write_json(path, value):
    pending = path.with_suffix(".pending")
    pending.write_text(json.dumps(value, indent=2) + "\n")
    pending.replace(path)


def process_identity(pid):
    # lstart follows the locale, and a member's shell may not have the controller's.
    result = sp.run(["ps", "-p", str(pid), "-o", "stat=,lstart="], text=True, capture_output=True,
                    env=os.environ | {"LC_ALL": "C"})
    fields = result.stdout.split(maxsplit=1)
    return fields[1].strip() if len(fields) == 2 and not fields[0].startswith("Z") else None


def lsof(*args):
    result = sp.run(["lsof", "-nP", *args], text=True, capture_output=True, timeout=5)
    if result.returncode not in (0, 1) or result.stderr:
        raise RuntimeError(f"lsof failed: {result.stderr.strip()}")
    return result.stdout.splitlines()


def cwd_matches(pid, project):
    return "n" + str(project) in lsof("-a", "-p", str(pid), "-d", "cwd", "-Fn")


def endpoint_for(path):
    return "unix://" + str(path)


def same_endpoint(left, right):
    if left.startswith("unix://") and right.startswith("unix://"):
        return Path(unquote(left[7:])).resolve() == Path(unquote(right[7:])).resolve()
    return left == right


class Probe:
    def __init__(self, root):
        self.root = root
        self.proj = root / "p"
        self.sock = root / "r.sock"
        self.endpoint = endpoint_for(self.sock)
        self.meta = read(root / "lab.json")
        if self.meta:
            if self.meta["endpoint"] != self.endpoint or self.meta["name"] != root.name:
                raise RuntimeError("lab.json does not belong to this lab directory")
            if self.meta["home"] != os.environ.get("HOME"):
                raise RuntimeError("HOME has changed since lab creation")
        size = len(os.fsencode(self.sock))
        if size > 103:
            raise RuntimeError(f"Rex socket path is {size} bytes; the limit is 103: {self.sock}")
        ambient = os.environ.get("REX_SERVER", "")
        if ambient and same_endpoint(ambient, self.endpoint):
            # Lab commands may also be called from inside their own guarded block.
            if not self.meta or os.environ.get("REXLAB_ROOT") != str(root):
                raise RuntimeError("lab endpoint is the caller's Rex endpoint")
        self.log = None
        self.server = None

    def project(self, name=None):
        if name is None:
            return self.proj
        if not NAME.fullmatch(name):
            raise RuntimeError(f"invalid lab project name: {name}")
        path = self.root / "projects" / name
        if path.resolve() != self.root.resolve() / "projects" / name:
            raise RuntimeError("lab project cannot follow a symlink")
        return path

    def team_project(self, team):
        return self.project(self.meta.get("projects", {}).get(team))

    def create_project(self, name):
        project = self.project(name)
        if not (project / ".git").is_dir():
            project.mkdir(parents=True, exist_ok=True)
            sp.run(["git", "init", "-q", str(project)], check=True)
        return project

    def project_roots(self):
        # A stopped team's project can still contain processes and fixtures.
        named = self.root / "projects"
        if not named.is_dir():
            return {self.proj}
        return {self.proj, *(self.project(path.name) for path in named.iterdir() if path.is_dir())}

    def owns_project_process(self, pid):
        return any(cwd_matches(pid, path) for path in self.project_roots())

    @property
    def installed_rules(self):
        return self.meta.get("installed_rules", False)

    @property
    def config(self):
        return self.root / ("config/rex/init.lua" if self.installed_rules else "init.lua")

    @property
    def binary(self):
        return self.root / "bin/hergy"

    @property
    def state(self):
        return self.root / "state-hergy/hergy"

    def env(self):
        env = {key: os.environ[key] for key in SAFE_ENV if key in os.environ}
        env.update(
            PATH=str(self.root / "bin") + os.pathsep + self.meta["path"],
            XDG_CONFIG_HOME=str(self.root / "config"),
            XDG_STATE_HOME=str(self.state.parent),
            ZDOTDIR=str(self.root / "zsh"),
            REX_SERVER=self.endpoint,
            REX_BIN_DIR=str(self.root / "bin"),
            REXLAB_ROOT=str(self.root),
            DISABLE_AUTOUPDATER="1",
            DISABLE_TELEMETRY="1",
        )
        return env

    def save(self):
        write_json(self.root / "lab.json", self.meta)

    def evidence_dir(self, command, commit):
        stamp = datetime.datetime.now(datetime.timezone.utc).strftime("%Y%m%dT%H%M%S.%fZ")
        directory = self.root.parent / "evidence" / f"{commit[:12]}-{stamp}-{command}"
        directory.mkdir(mode=0o700, parents=True)
        self.log = directory
        print(f"evidence: {directory}", file=sys.stderr)
        self.evidence("command", {"lab": self.root.name, "command": command, "commit": commit})
        return directory

    def evidence(self, event, value):
        if self.log is None:
            return
        with (self.log / "events.jsonl").open("a") as file:
            row = {"ns": time.time_ns(), "event": event, "data": value}
            print(ACCOUNT.sub("[account]", json.dumps(row, ensure_ascii=False)), file=file)

    def prepare(self, source, commit, installed_rules=False):
        if self.root.exists() or self.root.is_symlink():
            raise RuntimeError(f"lab directory already exists: {self.root}; run down first")
        if not os.environ.get("HOME"):
            raise RuntimeError("HOME is required")
        rex = shutil.which("rex")
        if not rex or not all(shutil.which(tool) for tool in ("claude", "codex", "go", "lsof")):
            raise RuntimeError("rex, claude, codex, go, and lsof must be on PATH")
        self.root.mkdir(mode=0o700)
        for folder in ("bin", "p", "zsh", "config", "state-hergy"):
            (self.root / folder).mkdir()
        self.meta = {
            "name": self.root.name, "home": os.environ["HOME"], "path": os.environ["PATH"],
            "rex": str(Path(rex).resolve()), "endpoint": self.endpoint, "socket": str(self.sock),
            "pid": None, "started": None, "source": str(source), "commit": commit,
            "dirty": bool(sp.check_output(["git", "-C", str(source), "status", "--porcelain"], text=True).strip()),
            "hergy": str(self.binary), "version": "", "teams": [], "projects": {}, "evidence": str(self.log),
        }
        if installed_rules:
            self.meta["installed_rules"] = True
        self.save()
        sp.run(["go", "build", "-o", str(self.binary), "."], cwd=source, check=True, timeout=180)
        self.meta["version"] = sp.check_output([self.binary, "--version"], text=True).strip()
        self.save()
        sp.run(["git", "init", "-q", str(self.proj)], check=True)
        env = self.env()
        (self.root / "zsh/.zshenv").write_text(
            "".join(f"export {key}={shlex.quote(env[key])}\n" for key in (
                "PATH", "REX_SERVER", "REX_BIN_DIR", "REXLAB_ROOT", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "ZDOTDIR"
            )) + "unset GY_ACTOR\n"
        )
        (self.root / "zsh/.zprofile").write_text(f"export PATH={shlex.quote(env['PATH'])}\n")
        if self.installed_rules:
            self.config.parent.mkdir()
        else:
            self.write_config()
        wrapper = self.root / "bin/rex"
        entry = shlex.join([sys.executable, str(HERE / "probe.py"), str(self.root)])
        wrapper.write_text(f'#!/bin/sh\nexec {entry} "$@"\n')
        wrapper.chmod(0o700)
        self.evidence("build", self.meta)

    def write_config(self, no_resume=()):
        binary = json.dumps(str(self.binary))
        config = [
            'rex.set("resume.trust.codex.flags.--no-daemon", "keep")',
            'rex.set("resume.trust.codex.flags.--model", { "keep", values = 1 })',
            'rex.set("resume.trust.codex.flags.-c", { "keep", values = 1 })',
            'rex.set("resume.trust.codex.flags.--config", { "keep", values = 1 })',
            'rex.set("resume.trust.codex.flags.-C", { "keep", values = 1 })',
            'rex.set("resume.trust.hergy-turns", {',
            f'  command = {{ {binary}, "turns", rex.match.name }},',
            '  flags = { ["-C"] = { "keep", values = 1 }, ["--lang"] = { "keep", values = 1 } },',
            '  detect = true,',
            '})',
        ]
        config.extend(f'rex.set("resume.trust.{agent}", false)' for agent in no_resume)
        self.config.write_text("\n".join(config) + "\n")

    def server_alive(self):
        pid = self.meta["pid"]
        return pid is not None and bool(self.meta["started"]) and process_identity(pid) == self.meta["started"]

    def owns_socket(self):
        if not self.server_alive() or not cwd_matches(self.meta["pid"], self.proj):
            return False
        if "n" + str(self.sock) not in lsof("-a", "-p", str(self.meta["pid"]), "-U", "-Fn"):
            return False
        try:
            if not stat.S_ISSOCK(self.sock.lstat().st_mode):
                return False
            with socket.socket(socket.AF_UNIX) as client:
                client.settimeout(1)
                client.connect(str(self.sock))
        except OSError:
            return False
        return True

    def guard(self):
        if not self.owns_socket():
            raise RuntimeError(f"socket is not accepting connections from the recorded Rex PID: {self.sock}")
        return [self.meta["rex"], "-S", self.endpoint, "--autostart=false"]

    def start(self):
        if self.sock.exists() or self.sock.is_symlink() or self.server_alive():
            raise RuntimeError("lab server or socket already exists")
        args = [self.meta["rex"], "-S", self.endpoint, "--autostart=false", "server", "run",
                "--listen", self.endpoint, "--state-dir", str(self.root / "state"),
                "--config", str(self.config)]
        with (self.log / "server.log").open("a") as log:
            self.server = sp.Popen(args, env=self.env(), cwd=self.proj, stdin=sp.DEVNULL,
                                   stdout=log, stderr=log, start_new_session=True)
        self.meta.update(pid=self.server.pid, started=process_identity(self.server.pid))
        self.save()
        self.evidence("server-start", {"pid": self.server.pid, "started": self.meta["started"], "argv": args})

        def ready():
            if self.server.poll() is not None:
                raise RuntimeError(f"dedicated Rex exited {self.server.returncode}; see server.log")
            return self.owns_socket()

        wait(15, ready, "dedicated Rex socket did not come up")
        self.server_status()

    def stop(self):
        if not self.server_alive():
            return
        pid = self.meta["pid"]
        if not cwd_matches(pid, self.proj):
            raise RuntimeError("recorded Rex process is outside the lab project")
        self.evidence("server-sigterm", {"pid": pid, "started": self.meta["started"]})
        os.kill(pid, signal.SIGTERM)
        if self.server is not None and self.server.pid == pid:
            self.server.wait(timeout=15)
        else:
            wait(15, lambda: not self.server_alive(), "dedicated Rex did not stop")
        if self.sock.exists():
            raise RuntimeError("dedicated Rex did not remove its socket")

    def rex(self, *args, required=True, save=False, timeout=20):
        argv = self.guard() + list(args)
        out = sp.run(argv, env=self.env(), cwd=self.proj, text=True, capture_output=True, timeout=timeout)
        if save or out.returncode:
            self.evidence("rex", {"args": args, "rc": out.returncode, "out": out.stdout, "err": out.stderr})
        if required and out.returncode:
            raise RuntimeError(f"rex {args[0]} exited {out.returncode}: {out.stderr.strip()}")
        return out

    def server_status(self):
        result = json.loads(self.rex("server", "status", "--json").stdout)
        if result.get("pid") != self.meta["pid"] or not same_endpoint(result.get("endpoint", ""), self.endpoint):
            raise RuntimeError("Rex replied for a different endpoint")
        return result

    def launch(self, label, argv, project=None):
        out = self.rex("new", label, "-c", str(project or self.proj), "--shell=none", "--keep-open",
                       "--json", "--", *argv, save=True)
        data = json.loads(out.stdout)
        return data["session_id"], data["initial_windows"][0]["block_ids"][0]

    def run_block(self, sid, label, argv, project=None):
        out = self.rex("run", "-s", sid, "-c", str(project or self.proj), "--label", label, "--keep-open",
                       "--focus=false", "--shell=none", "--json", "--", *argv, save=True)
        data = json.loads(out.stdout)
        return sid, data["block_ids"][0]

    def session_blocks(self, sid):
        view = json.loads(self.rex("api", "call", "-s", sid, "session.view").stdout)
        return [block for window in view.get("windows", []) for layer in window.get("layers", [])
                for block in layer.get("blocks", [])]

    def record(self, target, method):
        sid, bid = target
        out = self.rex("block", "call", "-s", sid, "-b", bid, method, required=False)
        return json.loads(out.stdout) if out.returncode == 0 else {}

    def screen(self, target):
        sid, bid = target
        out = self.rex("capture", "-s", sid, "-b", bid, "--format", "text", "--trim", "--unwrap",
                       required=False)
        return out.stdout if out.returncode == 0 else ""

    def key(self, target, key):
        sid, bid = target
        self.rex("send-key", "-s", sid, "-b", bid, key, save=True)

    def send(self, target, text):
        sid, bid = target
        for kind, payload in (
            ("paste", {"text": text}),
            ("key", {"key": "enter", "action": "press"}),
            ("key", {"key": "enter", "action": "release"}),
        ):
            body = {"session_id": sid, "block_id": bid, "event": {"type": kind, "payload": payload}}
            self.rex("api", "call", "-s", sid, "block.event", json.dumps(body), save=True)

    def close(self, target):
        sid, bid = target
        self.rex("block", "close", "-s", sid, bid, save=True)

    def sessions(self):
        out = self.rex("list", "--json")
        return json.loads(out.stdout)["sessions"]

    def processes(self):
        rows = sp.check_output(["ps", "-ax", "-o", "pid=,ppid=,comm="], text=True)
        processes = {}
        for line in rows.splitlines():
            fields = line.split(maxsplit=2)
            if len(fields) == 3:
                pid, parent, name = fields
                processes[int(pid)] = int(parent), Path(name).name
        return processes

    def descendants(self, processes):
        if not self.server_alive():
            return {}
        root = self.meta["pid"]
        owned = {root}
        while True:
            children = {pid for pid, (parent, _) in processes.items() if parent in owned}
            if children <= owned:
                return {pid: started for pid in owned - {root}
                        if (started := process_identity(pid)) is not None}
            owned.update(children)

    def fixture_processes(self):
        pids = {int(line[1:]) for project in self.project_roots() if project.is_dir()
                for line in lsof("-a", "-d", "cwd", "+D", str(project), "-Fpn") if line.startswith("p")}
        processes = self.processes()
        return {pid: processes[pid][1] for pid in pids if pid in processes}

    def cleanup(self):
        processes = self.processes()
        owned = self.descendants(processes)
        if self.owns_socket():
            for row in self.sessions():
                self.rex("kill", row["session_id"], save=True)
        self.stop()
        for pid, started in owned.items():
            if process_identity(pid) == started and self.owns_project_process(pid):
                try:
                    os.kill(pid, signal.SIGTERM)
                except ProcessLookupError:
                    pass
        wait(15, lambda: not any(process_identity(pid) == started for pid, started in owned.items()),
             "recorded Rex descendants are still running")
        remaining = self.fixture_processes()
        self.evidence("cleanup", {"server_pid": self.meta["pid"], "observed_descendants": sorted(owned),
                                  "remaining": remaining, "socket_exists": self.sock.exists()})
        if remaining:
            detail = ", ".join(f"{pid} ({name})" for pid, name in sorted(remaining.items()))
            raise RuntimeError(f"processes outside this lab's ownership are still in the project: {detail}")
        if self.sock.exists():
            raise RuntimeError("lab socket still exists")
        shutil.rmtree(self.root)


def scoped_args(args, endpoint):
    result = []
    pending = iter(args)
    for arg in pending:
        if arg == "--":
            return result + [arg, *pending]
        if arg in ("-S", "--server"):
            selected = next(pending, "")
        elif arg.startswith("--server="):
            selected = arg.partition("=")[2]
        elif arg.startswith("-S"):
            selected = arg[2:].removeprefix("=")
        elif arg == "--autostart=false":
            continue
        elif arg.startswith("--autostart"):
            raise RuntimeError("the lab wrapper disables Rex autostart")
        else:
            result.append(arg)
            continue
        if not same_endpoint(selected, endpoint):
            raise RuntimeError("the Rex command targets a different endpoint")
    return result


def forward(root, args):
    lab = Probe(Path(root))
    args = scoped_args(args, lab.endpoint)
    if args[:2] == ["server", "stop"]:
        raise RuntimeError("use rexlab down to stop the lab")
    argv = lab.guard()
    env = dict(os.environ, REX_SERVER=lab.endpoint)
    os.execve(argv[0], argv + args, env)


if __name__ == "__main__":
    try:
        forward(sys.argv[1], sys.argv[2:])
    except (OSError, RuntimeError, ValueError, sp.SubprocessError) as err:
        sys.exit(f"rexlab rex: {err}")
