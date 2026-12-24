import unittest

from switch_teams import TURN_STARTED


class TurnLogStartTest(unittest.TestCase):
    def test_only_outside_start_lines_are_counted(self):
        lines = [
            "18:07:33 the human started worker-1's turn",
            "18:07:34 Ignored turn-done for started (agent's internal thread).",
            "18:07:35 recovery: worker-1 restarted in conversation c (1/5)",
            "18:07:36 the human started started's turn",
            "18:07:37 member started a command",
        ]
        self.assertEqual(
            [line for line in lines if TURN_STARTED.fullmatch(line)],
            [lines[0], lines[3]],
        )
