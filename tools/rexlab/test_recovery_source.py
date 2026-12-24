"""Check the recovery settings that rexlab reads from a source checkout."""

import unittest
from pathlib import Path

from checks import recovery_graces, source_records_recovery
from no_status import GRACES as NO_STATUS_GRACES
from team import watcher_events


class RecoverySourceTest(unittest.TestCase):
    def test_reads_recovery_from_this_checkout(self):
        source = Path(__file__).resolve().parents[2]
        self.assertTrue(source_records_recovery(source))
        self.assertEqual(
            recovery_graces(source),
            {"QuietTerminal": 120, "RestingGrace": 20, "ShellGrace": 30},
        )
        self.assertEqual(
            recovery_graces(source, NO_STATUS_GRACES),
            {"QuietTerminal": 120, "RestingGrace": 20, "ReportGrace": 60},
        )

    def test_cleanup_diagnostics_are_not_watcher_events(self):
        watching = "18:07:31 Watching team demo"
        finished = "18:07:32 codex answered the human and stopped"
        cleanup = ('18:07:33 staffing: pane cleanup for "demo-codex" ("block:old") '
                   'failed: "codex answered the human and stopped"')
        self.assertEqual(list(watcher_events("\n".join((watching, cleanup, finished)))),
                         [watching, finished])
