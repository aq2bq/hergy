import contextlib
import io
import json
import os
from pathlib import Path
import runpy
import subprocess
import tempfile
import unittest
from unittest.mock import patch


class CheckWatchersTest(unittest.TestCase):
    def rows(self, locks):
        """Run the tool with one demo watcher per lock directory; None holds no lock."""
        with contextlib.ExitStack() as stack:
            root = Path(stack.enter_context(tempfile.TemporaryDirectory())).resolve()
            (root / "hergy/recovery").mkdir(parents=True)
            (root / "hergy/recovery/demo.json").write_text(json.dumps({"instance_id": "server"}))
            binary = root / "bin/hergy"
            binary.parent.mkdir()
            binary.write_text("")
            os.utime(binary, (0, 0))
            opened = {str(100 + i): place and root / place / "turns/demo.watcher.lock" for i, place in enumerate(locks)}

            def output(argv, **kwargs):
                if argv[0] == "rex":
                    return '{"instance_id": "server"}'
                if argv[0] == "ps":
                    return "".join(f"{pid} Fri Dec 25 19:00:00 2026 hergy turns demo -C /p\n" for pid in opened)
                return "hergy test\n"

            def run(argv, **kwargs):
                lock = opened[argv[argv.index("-p") + 1]]
                return subprocess.CompletedProcess(argv, 0, f"n{lock}\n" if lock else "n/dev/null\n")

            stack.enter_context(patch.dict(os.environ, XDG_STATE_HOME=str(root)))
            stack.enter_context(patch("shutil.which", return_value=str(binary)))
            stack.enter_context(patch("subprocess.check_output", side_effect=output))
            stack.enter_context(patch("subprocess.run", side_effect=run))
            printed = stack.enter_context(contextlib.redirect_stdout(io.StringIO()))
            with self.assertRaises(SystemExit) as end:
                runpy.run_path(str(Path(__file__).with_name("check_watchers.py")), run_name="__main__")
            self.assertEqual(end.exception.code, False)
            return [line.split()[3] for line in printed.getvalue().splitlines() if line.startswith("ok ")]

    def test_a_watcher_of_another_state_directory_is_left_out(self):
        self.assertEqual(self.rows(["hergy", "lab/hergy"]), ["100"])

    def test_two_watchers_of_this_state_directory_are_both_shown(self):
        self.assertEqual(self.rows(["hergy", "hergy"]), ["100", "101"])

    def test_a_watcher_without_a_lock_is_still_shown(self):
        self.assertEqual(self.rows([None]), ["100"])


if __name__ == "__main__":
    unittest.main()
