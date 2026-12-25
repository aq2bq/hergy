import contextlib
from http.server import ThreadingHTTPServer
import io
import json
from pathlib import Path
import threading
import unittest
from urllib.request import Request, urlopen

import openai_stub


class OpenAIStubTest(unittest.TestCase):
    def test_the_profile_reaches_the_stub_and_the_request_is_printed(self):
        server = ThreadingHTTPServer(("127.0.0.1", 0), openai_stub.Handler)
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        threading.Thread(target=server.serve_forever, daemon=True).start()
        env = openai_stub.profile(server.server_port, Path("/lab"))["env"]
        self.assertEqual(env["XDG_DATA_HOME"], "/lab/opencode")
        base = json.loads(env["OPENCODE_CONFIG_CONTENT"])["providers"]["opencode-go"]["settings"]["baseURL"]
        body = json.dumps({"model": "m", "reasoning_effort": "high", "stream": True}).encode()
        with contextlib.redirect_stdout(io.StringIO()) as printed:
            with urlopen(Request(f"{base}/chat/completions", body), timeout=5) as response:
                answer = response.read().decode()
        self.assertEqual(json.loads(printed.getvalue()), {"model": "m", "reasoning_effort": "high"})
        self.assertIn(openai_stub.REPLY, answer)
        self.assertTrue(answer.endswith("data: [DONE]\n\n"))


if __name__ == "__main__":
    unittest.main()
