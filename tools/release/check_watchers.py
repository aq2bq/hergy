"""Show whether every watcher of this hergy state runs the installed hergy and has recorded the current Rex instance. Reads only."""
import json, os, shutil, subprocess as sp, time
from pathlib import Path

state = Path(os.environ.get("XDG_STATE_HOME") or Path.home() / ".local/state") / "hergy"
binary = Path(shutil.which("hergy"))
instance = json.loads(sp.check_output(["rex", "server", "status", "--json"]))["instance_id"]


def elsewhere(pid, team):
    """Whether the watcher holds the same team's lock in another state directory, such as a lab's."""
    opened = sp.run(["lsof", "-a", "-p", pid, "-Fn"], stdout=sp.PIPE, stderr=sp.DEVNULL, text=True).stdout
    locks = [Path(line[1:]) for line in opened.splitlines() if line.startswith("n") and line.endswith(f"/{team}.watcher.lock")]
    return bool(locks) and (state / "turns").resolve() not in [lock.parent.resolve() for lock in locks]


print(sp.check_output([binary, "--version"], text=True).strip(), "| instance", instance)
bad = 0
for line in sp.check_output(["ps", "-axo", "pid=,lstart=,command="], text=True, env={**os.environ, "LC_ALL": "C"}).splitlines():
    f = line.split()
    if len(f) < 9 or Path(f[6]).name != "hergy" or f[7] != "turns" or elsewhere(f[0], f[8]):
        continue
    started = time.mktime(time.strptime(" ".join(f[1:6]), "%a %b %d %H:%M:%S %Y"))
    try:
        seen = json.loads((state / f"recovery/{f[8]}.json").read_text()).get("instance_id")
    except FileNotFoundError:
        seen = None
    ok = started >= int(binary.stat().st_mtime) and seen == instance
    bad += not ok
    print("ok " if ok else "NOT", f"{f[8]:24} pid {f[0]:>6}", "started after install" if started >= int(binary.stat().st_mtime) else "started before install",
          "| instance", "recorded" if seen == instance else seen or "not recorded")
print("not switched:", bad)
raise SystemExit(bool(bad))
