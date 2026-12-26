import contextlib
import io
import json
import os
from pathlib import Path
import runpy
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from switch_teams import TURN_STARTED


class SwitchTeamsTest(unittest.TestCase):
    def setUp(self):
        stack = contextlib.ExitStack()
        self.addCleanup(stack.close)
        root = Path(stack.enter_context(tempfile.TemporaryDirectory()))
        self.state = root / "hergy"
        (self.state / "turns").mkdir(parents=True)
        (self.state / "turns/demo.json").write_text("{}")
        (self.state / "turns/demo.log").write_text("")
        (self.state / "recovery").mkdir()
        self.record_path = self.state / "recovery/demo.json"
        self.record = {
            "generation": "fixture-launch",
            "instance_id": "fixture-server",
            "since": "2026-01-02T03:04:05Z",
            "members": {"demo-a": {"phase": "settled"}, "demo-b": {"phase": "ended"}},
        }
        self.after_apply = None
        self.applied = False
        self.script = Path(__file__).with_name("switch_teams.py")
        stack.enter_context(patch.dict(os.environ, XDG_STATE_HOME=str(root)))
        stack.enter_context(patch.object(sys, "argv", [str(self.script), "demo"]))
        stack.enter_context(patch.object(tempfile, "gettempdir", return_value=str(root)))
        stack.enter_context(patch("time.sleep"))
        self.commands = stack.enter_context(patch("subprocess.run", side_effect=self.fake_run))
        self.output = stack.enter_context(contextlib.redirect_stdout(io.StringIO()))

    def fake_run(self, argv, **kwargs):
        output = ""
        if argv[0] == "hergy":
            self.assertEqual(argv, ["hergy", "status", "demo", "--json"])
            output = json.dumps({"watching": True, "members": [{"name": "a", "state": "idle"}]})
        else:
            self.assertEqual(argv[0], "python3")
            script = Path(argv[1]).name
            if script == "members.py" and argv[2] == "save":
                Path(argv[3]).write_text("{}")
            elif script == "check_watchers.py":
                output = "ok demo pid 123"
            elif script == "switch_watcher.py" and "--apply" in argv:
                self.applied = True
                if self.after_apply is not None:
                    self.record_path.write_text(json.dumps(self.after_apply))
            else:
                self.assertIn(script, ("members.py", "switch_watcher.py"))
        return subprocess.CompletedProcess(argv, 0, output, "")

    def test_switch_allows_a_settled_record_with_an_existing_since(self):
        self.record_path.write_text(json.dumps(self.record))
        self.after_apply = {
            **self.record,
            "recovery_model": {
                "version": 1,
                "launch": self.record["generation"],
                "server_instance": self.record["instance_id"],
                "epoch_since": self.record["since"],
                "members": self.record["members"],
            },
        }
        runpy.run_path(str(self.script), run_name="__main__")
        self.assertTrue(self.applied)
        self.assertIn("ok demo", self.output.getvalue())

    def test_switch_halts_for_an_active_phase_without_since(self):
        del self.record["since"]
        self.record["members"]["demo-a"]["phase"] = "waiting"
        self.record_path.write_text(json.dumps(self.record))
        with self.assertRaisesRegex(SystemExit, "HALT demo: recovery in progress.*waiting"):
            runpy.run_path(str(self.script), run_name="__main__")
        self.assertFalse(self.applied)

    def test_switch_halts_when_since_changes_despite_terminal_phases(self):
        self.record_path.write_text(json.dumps(self.record))
        self.after_apply = {**self.record, "since": "2026-01-02T03:05:06Z"}
        with self.assertRaisesRegex(SystemExit, "HALT demo: recovery since"):
            runpy.run_path(str(self.script), run_name="__main__")
        self.assertTrue(self.applied)

    def write_questions(self, *questions):
        (self.state / "turns/demo.json").write_text(json.dumps({
            "turntaking": {"rollback_questions": questions},
        }))

    def test_rollback_defers_a_remote_only_question_even_with_working_ok(self):
        self.write_questions({"member": "demo-a", "waiting": ["@studio", "@audit/writer"]})
        sys.argv.extend(["--rollback", "--working-ok"])
        runpy.run_path(str(self.script), run_name="__main__")
        self.commands.assert_not_called()
        self.assertIn(
            "LATER demo: demo-a has an unasked question (waiting: @studio, @audit/writer). "
            "Run again after the question is asked.",
            self.output.getvalue(),
        )

    def test_rollback_switches_with_mixed_waiters_or_no_waiter(self):
        self.record_path.write_text(json.dumps(self.record))
        self.write_questions(
            {"member": "demo-a", "waiting": ["@studio", "demo-b"]},
            {"member": "demo-b", "waiting": []},
        )
        sys.argv.append("--rollback")
        runpy.run_path(str(self.script), run_name="__main__")
        self.assertTrue(self.applied)
        self.assertIn("ok demo", self.output.getvalue())

    def test_rollback_switches_without_saved_questions(self):
        self.record_path.write_text(json.dumps(self.record))
        sys.argv.append("--rollback")
        runpy.run_path(str(self.script), run_name="__main__")
        self.assertTrue(self.applied)
        self.assertIn("ok demo", self.output.getvalue())

    def test_forward_switch_does_not_read_rollback_questions(self):
        self.record_path.write_text(json.dumps(self.record))
        self.write_questions({"member": "demo-a", "waiting": ["@studio"]})
        with patch("turn_rollback.pending_questions") as pending:
            runpy.run_path(str(self.script), run_name="__main__")
        pending.assert_not_called()
        self.assertTrue(self.applied)
        self.assertIn("ok demo", self.output.getvalue())


class TurnLogStartTest(unittest.TestCase):
    def test_only_outside_start_lines_are_counted(self):
        lines = [
            "18:07:33 the human started worker-1's turn",
            "18:07:34 Ignored turn-done for started (agent's internal thread).",
            "18:07:35 recovery: worker-1 restarted in conversation c (1/5)",
            "18:07:36 the human started started's turn",
            "18:07:37 member started a command",
            "18:07:38 staffing: pane cleanup for \"demo-lead\" (\"block:old\") failed: \"close failed\"",
            "18:07:39 staffing: pane cleanup for \"demo-lead\" (\"block:old\") complete",
        ]
        self.assertEqual(
            [line for line in lines if TURN_STARTED.fullmatch(line)],
            [lines[0], lines[3]],
        )
