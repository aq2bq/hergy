"""Check the recovery settings that rexlab reads from a source checkout."""

import unittest
from pathlib import Path

from checks import recovery_graces, source_records_recovery
from no_status import GRACES as NO_STATUS_GRACES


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
