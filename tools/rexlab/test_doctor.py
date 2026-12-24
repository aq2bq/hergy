import contextlib
import io
import json
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

import lab
from probe import Probe


class DoctorVersionTest(unittest.TestCase):
    def setUp(self):
        stack = contextlib.ExitStack()
        self.addCleanup(stack.close)
        checkout = Path(stack.enter_context(tempfile.TemporaryDirectory()))
        self.probe = Probe(checkout / ".local/rexlab/trial")
        self.probe.root.mkdir(parents=True)
        self.original = "hergy v0.17.0"
        self.replacement = "hergy v0.18.0"
        self.probe.meta = {
            "name": "trial", "home": os.environ["HOME"], "endpoint": self.probe.endpoint,
            "version": self.original, "commit": "fixture-commit", "installed_rules": True,
            "witness_session": "old", "witness_nonce": "old-nonce", "witness_origin": "new block",
        }
        self.probe.save()
        self.witnesses = {"old": ("old-nonce", self.original)}
        self.witness_version = self.replacement

        def launch(label, argv):
            self.witnesses["new"] = (argv[-1], self.witness_version)
            return "new", "block:new"

        def screen(pane):
            nonce, version = self.witnesses[pane[0]]
            report = {"hergy": str(self.probe.binary), "version": version,
                      "endpoint": self.probe.endpoint, "home": os.environ["HOME"],
                      "block": pane[1], "cwd": str(self.probe.proj), "clean": True, "pid": 42}
            return f"REXLAB {nonce} " + json.dumps(report)

        stack.enter_context(patch.object(lab, "main_checkout", return_value=checkout))
        stack.enter_context(patch.object(lab, "config_report", return_value=({}, {})))
        stack.enter_context(patch.object(lab.sp, "check_output", return_value=self.replacement + "\n"))
        stack.enter_context(patch.object(Probe, "server_status", return_value={"endpoint": self.probe.endpoint}))
        stack.enter_context(patch.object(Probe, "launch", side_effect=launch))
        stack.enter_context(patch.object(Probe, "screen", side_effect=screen))
        stack.enter_context(patch.object(Probe, "session_blocks", side_effect=lambda sid: [{"block_id": f"block:{sid}"}]))
        stack.enter_context(patch.object(Probe, "record", return_value={"foreground": {"pid": 42}}))
        self.rex = stack.enter_context(patch.object(Probe, "rex"))

    def doctor(self, *args):
        argv = ["lab.py", "--lab", "trial", "doctor", *args]
        with patch.object(sys, "argv", argv), contextlib.redirect_stdout(io.StringIO()) as output:
            with contextlib.redirect_stderr(io.StringIO()):
                lab.main()
        return json.loads(output.getvalue())

    def test_records_verified_replacement_and_preserves_original_version(self):
        with self.assertRaisesRegex(RuntimeError, "doctor failed: binary"):
            self.doctor()

        updated = self.doctor("--expect-version", self.replacement)
        self.assertTrue(updated["checks"]["binary"])
        self.rex.assert_called_once_with("kill", "old")
        saved = Probe(self.probe.root).meta
        self.assertEqual(saved["version"], self.original)
        self.assertEqual(saved["expected_version"], self.replacement)
        self.assertTrue(self.doctor()["checks"]["binary"])

    def test_keeps_expectation_when_host_or_witness_version_differs(self):
        with self.assertRaisesRegex(RuntimeError, "lab hergy reports"):
            self.doctor("--expect-version", self.original)
        self.rex.assert_not_called()

        self.witness_version = self.original
        with self.assertRaisesRegex(RuntimeError, "doctor failed: binary"):
            self.doctor("--expect-version", self.replacement)
        self.assertNotIn("expected_version", Probe(self.probe.root).meta)
