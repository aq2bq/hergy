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
        self.script = Path(__file__).with_name("switch_teams.py")
        stack.enter_context(patch.dict(os.environ, XDG_STATE_HOME=str(root)))
        stack.enter_context(patch.object(sys, "argv", [str(self.script), "demo"]))
        stack.enter_context(patch.object(tempfile, "gettempdir", return_value=str(root)))
        stack.enter_context(patch("time.sleep"))
        stack.enter_context(patch("subprocess.run", side_effect=self.fake_run))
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
            else:
                self.assertIn(script, ("members.py", "switch_watcher.py"))
        return subprocess.CompletedProcess(argv, 0, output, "")

    def test_switch_allows_a_settled_record_with_an_existing_since(self):
        self.record_path.write_text(json.dumps(self.record))
        runpy.run_path(str(self.script), run_name="__main__")
        self.assertIn("ok demo", self.output.getvalue())
