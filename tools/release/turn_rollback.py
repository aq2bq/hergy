"""Read the saved questions that a v0.17 watcher cannot continue."""

import json
import os
from pathlib import Path


def pending_questions(team, state_home=None):
    base = state_home or Path(os.environ.get("XDG_STATE_HOME") or Path.home() / ".local/state")
    path = base / "hergy" / "turns" / f"{team}.json"
    try:
        value = json.loads(path.read_text())
    except FileNotFoundError:
        return []
    return value.get("turntaking", {}).get("rollback_questions", [])


def show_pending_questions(team):
    for question in pending_questions(team):
        print(
            f"{team}: unasked question for {question['member']}, "
            f"waiting: {', '.join(question.get('waiting') or [])}\n{question['reply']}",
            flush=True,
        )
