"""Run the lab's Codex turn notification without invoking an inherited notifier."""

import os
from pathlib import Path
import sys

sys.dont_write_bytecode = True

from probe import Probe, read


def main():
    root, team, member, *payload = sys.argv[1:]
    lab = Probe(Path(root))
    lab.guard()
    state = read(lab.state / f"teams/{team}.json")
    attempt = state.get("rex_attempts", {}).get(f"{team}-{member}", {})
    if not attempt.get("block_id") or os.environ.get("REX_BLOCK") != attempt["block_id"]:
        raise RuntimeError("Codex notification did not come from the registered lab block")
    env = dict(os.environ, HERGY_REX_GENERATION=state["generation"], HERGY_REX_ATTEMPT=attempt["id"],
               XDG_STATE_HOME=str(lab.state.parent), HERGY_NOTIFY_THEN="")
    args = [str(lab.binary), "turn-done", team, member, *payload]
    os.execve(args[0], args, env)


if __name__ == "__main__":
    try:
        main()
    except (OSError, RuntimeError, ValueError) as err:
        sys.exit(f"rexlab notify: {err}")
