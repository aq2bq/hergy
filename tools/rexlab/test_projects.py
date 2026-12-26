from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from lab import begin, member_down, member_up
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

    @patch("lab.doctor")
    @patch("lab.member_tool.identity")
    @patch("lab.member_tool.request", return_value={"exit_code": 0})
    @patch.object(Team, "finish_up", return_value={"claude": "one", "codex": "two"})
    def test_member_down_releases_the_name_and_keeps_the_project_for_cleanup(self, finish, request, identity, doctor):
        caller = Team(self.lab, "studio")
        for member in ("claude", "codex"):
            result = member_up(caller, member, "audit", "review", ["--session", "audit"])
            audit = request.call_args.kwargs["target"]
            self.assertEqual(result["project"], str(audit.project))
            self.assertTrue((audit.project / ".hergy/teams/audit/team.yaml").is_file())
            self.assertEqual(request.call_args.args, (caller, member, ["up", "audit", "--timeout", "40000",
                                                                        "--session", "audit"]))
            self.assertEqual(member_down(caller, member, "audit"), {"exit_code": 0})
            self.assertEqual(request.call_args.args, (caller, member, ["down", "audit"]))
            self.assertEqual(self.lab.meta["teams"], ["studio"])
            self.assertEqual(self.lab.meta["projects"], {})
            self.assertIn(audit.project, self.lab.project_roots())

    @patch("lab.member_tool.request", return_value={"exit_code": 1})
    def test_failed_member_down_keeps_the_team_registered_in_the_lab(self, request):
        self.lab.meta["teams"].append("audit")
        self.lab.meta["projects"]["audit"] = "review"
        result = member_down(Team(self.lab, "studio"), "codex", "audit")
        self.assertEqual(result["exit_code"], 1)
        self.assertEqual(self.lab.meta["teams"], ["studio", "audit"])
        self.assertEqual(self.lab.meta["projects"], {"audit": "review"})

    @patch("lab.doctor")
    @patch("lab.member_tool.identity")
    @patch("lab.member_tool.request", return_value={"exit_code": 1, "stdout": "", "stderr": "session exists"})
    def test_member_up_failure_before_registration_releases_the_name(self, request, identity, doctor):
        with self.assertRaisesRegex(RuntimeError, "session exists"):
            member_up(Team(self.lab, "studio"), "claude", "audit", "review", ["--session", "audit"])
        self.assertEqual(self.lab.meta["teams"], ["studio"])
        self.assertEqual(self.lab.meta["projects"], {})

    @patch("lab.doctor")
    @patch.object(Team, "up", side_effect=RuntimeError("hergy up exited 1"))
    def test_up_failure_before_registration_releases_the_name(self, up, doctor):
        with self.assertRaisesRegex(RuntimeError, "hergy up exited 1"):
            begin(self.lab, None, "audit", project="review")
        self.assertEqual(self.lab.meta["teams"], ["studio"])
        self.assertEqual(self.lab.meta["projects"], {})

    def test_trust_choice_repeats_a_key_the_prompt_ignored(self):
        no, yes = "❯ No, exit\n  Yes, I trust this folder", "  No, exit\n❯ Yes, I trust this folder"
        keys = []
        self.lab.key = lambda target, key: keys.append(key)
        self.lab.screen = lambda target: yes if keys.count("down") == 2 else no
        with patch("probe.time.sleep"), patch("probe.time.monotonic", side_effect=range(100)):
            Team(self.lab, "studio").accept("pane", r"❯\s*Yes, I trust this folder", no)
        self.assertEqual(keys, ["down", "down", "enter"])

    def test_only_commands_with_a_project_get_the_directory(self):
        studio = Team(self.lab, "studio")
        self.assertIn("-C", studio.command("status", "studio"))
        for name in ("link", "unlink", "transcript"):
            self.assertNotIn("-C", studio.command(name, "studio"))
