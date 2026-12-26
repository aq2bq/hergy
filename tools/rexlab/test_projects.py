from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from lab import begin
from probe import Probe
from team import Team


class ProjectsTest(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.lab = Probe(Path(directory.name) / "trial")
        self.lab.root.mkdir()
        self.lab.meta = {"teams": ["studio"], "projects": {}, "commit": "abc",
                         "version": "fixture", "pid": 1}
        self.lab.save()

    @patch("lab.doctor")
    @patch.object(Team, "up", return_value={})
    def test_three_teams_can_use_distinct_project_roots(self, up, doctor):
        for team, project in (("audit", "review"), ("design", "plans")):
            result = begin(self.lab, None, team, project=project, extra=["--parent", "studio"])
            root = self.lab.team_project(team)
            self.assertEqual(result["project"], str(root))
            self.assertTrue((root / ".git").is_dir())
        self.assertEqual(self.lab.team_project("studio"), self.lab.proj)
        self.assertEqual(len(self.lab.project_roots()), 3)
        self.assertEqual(up.call_count, 2)
        up.assert_called_with(["--parent", "studio"])
        with self.assertRaisesRegex(RuntimeError, "at most three teams"):
            begin(self.lab, None, "fourth")

    def test_up_cannot_redirect_the_lab(self):
        for flag in ("-C", "--dir=/other", "--host=other", "-host=other", "--as", "--dry-run"):
            with self.subTest(flag=flag), self.assertRaisesRegex(RuntimeError, "controlled by the lab"):
                begin(self.lab, None, "audit", extra=[flag])
        self.assertEqual(self.lab.meta["teams"], ["studio"])

    def test_project_rejects_escape_and_symlink(self):
        with self.assertRaisesRegex(RuntimeError, "invalid lab project"):
            self.lab.project("../other")
        (self.lab.root / "projects").mkdir()
        (self.lab.root / "projects/studio").symlink_to(Path(self.lab.root).parent)
        with self.assertRaisesRegex(RuntimeError, "cannot follow a symlink"):
            self.lab.project("studio")
