import json
import tempfile
import unittest
from pathlib import Path

from turn_rollback import pending_questions


class TurnRollbackTest(unittest.TestCase):
    def test_reads_the_model_only(self):
        with tempfile.TemporaryDirectory() as root:
            base = Path(root)
            path = base / "hergy" / "turns" / "demo.json"
            path.parent.mkdir(parents=True)
            self.assertEqual(pending_questions("demo", base), [])
            legacy = {"asked": {"dev": {"text": "already asked"}}}
            path.write_text(json.dumps(legacy))
            self.assertEqual(pending_questions("demo", base), [])
            pending = [{"member": "dev", "reply": "late reply", "waiting": ["lead"]}]
            path.write_text(json.dumps({
                **legacy, "turntaking": {"rollback_questions": pending},
            }))
            self.assertEqual(pending_questions("demo", base), pending)
