import subprocess
import unittest
from unittest.mock import patch

from switch_watcher import running


class WatcherStartupTest(unittest.TestCase):
    pane = ("session", "watcher")

    @patch("switch_watcher.process", return_value={"last_exit": {"exit_code": 42}})
    @patch("switch_watcher.out")
    def test_failure_reports_the_exit_and_screen_tail(self, out, _process):
        out.return_value = "\n".join(["first unrelated line"] + ["later line"] * 29 + ["watcher startup error"])
        with self.assertRaises(SystemExit) as stopped:
            running(self.pane)
        message = str(stopped.exception)
        self.assertIn("exit 42", message)
        self.assertIn("watcher startup error", message)
        self.assertNotIn("first unrelated line", message)
        out.assert_called_once_with("rex", "capture", "-s", "session", "-b", "watcher", "--trim")

    @patch("switch_watcher.process", return_value={"last_exit": {"exit_code": 42}})
    @patch("switch_watcher.out", side_effect=subprocess.CalledProcessError(1, "rex capture"))
    def test_failure_reports_when_the_screen_cannot_be_read(self, _out, _process):
        with self.assertRaisesRegex(SystemExit, r"(?s)exit 42.*could not read.*screen"):
            running(self.pane)

    @patch("switch_watcher.process", side_effect=subprocess.CalledProcessError(1, "rex process"))
    @patch("switch_watcher.rex", return_value={"windows": []})
    def test_a_pane_that_disappears_is_reported_as_an_early_exit(self, rex, _process):
        with self.assertRaisesRegex(SystemExit, r"watcher exited immediately.*Rex closed"):
            running(self.pane)
        rex.assert_called_once_with("api", "call", "-s", "session", "session.view")
