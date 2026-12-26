import os
from pathlib import Path
import subprocess as sp
import tempfile
import unittest
from unittest.mock import patch

import member_tool
from probe import Probe, read, write_json
from team import Team


class MemberToolTest(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.lab = Probe(Path(directory.name).resolve() / "trial")
        self.lab.meta = {"path": "/usr/bin", "teams": ["audit"], "projects": {"audit": "review"}}
        self.team = Team(self.lab, "audit")
        self.team.registered.parent.mkdir(parents=True)
        self.registration = {"generation": "run1", "workspace": {"id": "session:a"},
                             "rex_attempts": {"audit-codex": {"id": "inv1", "block_id": "block:a"}}}
        write_json(self.team.registered, self.registration)
        self.caller = member_tool.identity(self.team, "codex")
        self.token = "a" * 32
        self.pending, self.outcome = member_tool.paths(self.lab, self.token)
        self.pending.parent.mkdir()
        self.job = {"team": "audit", "member": "codex", "caller": self.caller,
                    "argv": ["tell", "@studio", "a; b"]}
        write_json(self.pending, self.job)

    def execute(self, member="codex"):
        return member_tool.execute(self.lab, self.team, member, {"request": self.token})

    @patch.object(member_tool, "from_pane", return_value=True)
    @patch.object(member_tool.sp, "run")
    def test_invokes_only_the_lab_binary_with_the_bound_sender_and_consumes_request(self, run, from_pane):
        run.return_value = sp.CompletedProcess([], 7, stdout="output", stderr="error")
        with patch.dict(os.environ, {"XDG_STATE_HOME": "/elsewhere", "REX_SERVER": "unix:///other",
                                    "CODEX_HOME": "/agent-config"}):
            result = self.execute()
        argv = run.call_args.args[0]
        self.assertEqual(argv, [str(self.lab.binary), "tell", "@studio", "a; b",
                                "-C", str(self.team.project), "--lang", "en"])
        env = run.call_args.kwargs["env"]
        self.assertEqual(env["REX_SERVER"], self.lab.endpoint)
        self.assertEqual(env["CODEX_HOME"], "/agent-config")
        self.assertEqual(env["XDG_STATE_HOME"], str(self.lab.state.parent))
        self.assertEqual(env["REX_BLOCK"], "block:a")
        self.assertEqual(env["REX_SESSION"], "session:a")
        self.assertEqual(run.call_args.kwargs["cwd"], self.team.project)
        self.assertEqual(result["exit_code"], 7)
        self.assertEqual(read(self.outcome), result)
        self.assertFalse(self.pending.exists())
        with self.assertRaisesRegex(RuntimeError, "request is absent"):
            self.execute()
        run.assert_called_once()

    @patch.object(member_tool, "from_pane", return_value=False)
    def test_rejects_another_member_unregistered_process_and_replacement(self, from_pane):
        with self.assertRaisesRegex(RuntimeError, "belongs to another member"):
            self.execute("claude")
        with self.assertRaisesRegex(RuntimeError, "registered Rex pane"):
            self.execute()
        self.registration["rex_attempts"]["audit-codex"]["id"] = "inv2"
        write_json(self.team.registered, self.registration)
        from_pane.return_value = True
        with self.assertRaisesRegex(RuntimeError, "registered Rex pane"):
            self.execute()
        self.assertTrue(self.pending.exists())
        self.assertFalse(self.outcome.exists())

    def test_requires_a_process_in_the_registered_pane(self):
        self.lab.record = lambda target, method: {"foreground": {"pid": 10}}
        self.lab.processes = lambda: {30: (20, "python"), 20: (10, "codex"), 10: (1, "rex")}
        with patch.object(os, "getpid", return_value=30):
            with patch.dict(os.environ, {"REX_SERVER": self.lab.endpoint, "REX_BLOCK": "block:a"}):
                self.assertTrue(member_tool.from_pane(self.lab, self.caller))
                self.lab.processes = lambda: {30: (1, "python"), 10: (1, "rex")}
                self.assertFalse(member_tool.from_pane(self.lab, self.caller))
            with patch.dict(os.environ, {"REX_SERVER": "unix:///other", "REX_BLOCK": "block:a"}):
                self.assertFalse(member_tool.from_pane(self.lab, self.caller))

    def test_command_cannot_override_the_project_or_sender(self):
        for argv in (["install", "rex"], ["status", "-C", "/other"], ["status", "--C=/other"],
                     ["tell", "codex", "x", "--from=human"], ["tell", "codex", "x", "-from=human"]):
            with self.subTest(argv=argv), self.assertRaises(RuntimeError):
                member_tool.validate(argv)

    def test_observe_uses_recipient_user_messages_and_watcher_log(self):
        archive = self.lab.root / "transcript.jsonl"
        archive.write_text(
            '{"type":"response_item","payload":{"type":"message","role":"assistant","content":"marker"}}\n'
            '{"type":"response_item","payload":{"type":"message","role":"user","content":"From studio: marker"}}\n')
        self.team.session = lambda member: "conversation"
        self.team.archive = lambda member, session: archive
        self.team.turns_log.parent.mkdir()
        self.team.turns_log.write_text("20:00:00 Watching team audit\n20:00:01 delivered marker\n")
        result = self.team.observe("codex", "marker", "delivered", 1)
        self.assertEqual(result["conversation"], ["From studio: marker"])
        self.assertEqual(result["watcher"], ["20:00:01 delivered marker"])
