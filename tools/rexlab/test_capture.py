from pathlib import Path
import subprocess as sp
import tempfile
import unittest

from probe import Probe, write_json
from team import Team


class CaptureTest(unittest.TestCase):
    def setUp(self):
        checkout = tempfile.TemporaryDirectory()
        self.addCleanup(checkout.cleanup)
        self.lab = Probe(Path(checkout.name) / ".local/rexlab/trial")
        self.team = Team(self.lab, "probe")
        self.team.registered.parent.mkdir(parents=True)
        write_json(self.team.registered, {
            "workspace": {"id": "session:s1"},
            "rex_attempts": {
                "probe-claude": {"block_id": "block:claude"},
                "probe-codex": {"block_id": "block:member"},
                "probe-scout": {"block_id": "block:worker"},
            },
        })
        self.calls = []

        def rex(*args, **_):
            self.calls.append(args)
            return sp.CompletedProcess(args, 0, stdout="screen of " + args[4], stderr="")

        self.lab.rex = rex

    def test_member_and_worker_are_resolved_from_state(self):
        self.assertEqual(self.team.capture("codex"), "screen of block:member")
        self.assertEqual(self.team.capture("scout"), "screen of block:worker")
        self.assertEqual(self.calls[0][:5], ("capture", "-s", "session:s1", "-b", "block:member"))

    def test_unknown_name_names_the_missing_block(self):
        with self.assertRaisesRegex(RuntimeError, "probe/ghost: no current Rex block"):
            self.team.capture("ghost")

    def test_watcher_is_found_by_its_label(self):
        self.lab.session_blocks = lambda sid: [{"block_id": "block:turns", "label": "probe-turns"}]
        self.lab.record = lambda target, method: {"foreground": {"path": str(self.lab.binary)}}
        self.assertEqual(self.team.capture("turns"), "screen of block:turns")

    def test_missing_watcher_is_an_error(self):
        self.lab.session_blocks = lambda sid: []
        with self.assertRaisesRegex(RuntimeError, "no running watcher block"):
            self.team.capture("turns")


if __name__ == "__main__":
    unittest.main()
