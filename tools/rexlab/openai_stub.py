#!/usr/bin/env python3
"""Stand in for a model provider so OpenCode can run in a lab without sending anything out.

openai_stub.py <lab directory>

Prints an OpenCode profile for the lab's .hergy/profiles.yaml, then one line per request
with the model and effort it received. OpenCode also asks a small model for a title.
Runs until interrupted.
"""

from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
import sys

MODEL = "deepseek-v4.1-flash"
REPLY = "REXLAB_READY"


def profile(port, lab):
    # A built-in provider with only its address and key replaced. For a provider that exists
    # in the config alone, OpenCode may ask to connect an integration or start another model.
    # The empty data directory hides the normal keys.
    config = {"providers": {"opencode-go": {
        "settings": {"baseURL": f"http://127.0.0.1:{port}/v1", "apiKey": "synthetic"}}}}
    return {"kind": "opencode", "model": f"opencode-go/{MODEL}", "effort": "high", "args": ["--standalone"],
            "env": {"XDG_DATA_HOME": str(lab / "opencode"), "OPENCODE_API_KEY": "synthetic",
                    "OPENCODE_CONFIG_CONTENT": json.dumps(config)}}


def chunks(model):
    def chunk(delta, finish=None, **rest):
        return {"id": "stub", "object": "chat.completion.chunk", "created": 1, "model": model,
                "choices": [{"index": 0, "delta": delta, "finish_reason": finish}], **rest}

    usage = {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}
    rows = [json.dumps(chunk({"role": "assistant", "content": REPLY})), json.dumps(chunk({}, "stop", usage=usage)), "[DONE]"]
    return "".join(f"data: {row}\n\n" for row in rows).encode()


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def answer(self, kind, body):
        self.send_response(200)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        self.answer("application/json", json.dumps({"object": "list", "data": [{"id": MODEL, "object": "model"}]}).encode())

    def do_POST(self):
        request = json.loads(self.rfile.read(int(self.headers.get("Content-Length", "0"))) or b"{}")
        print(json.dumps({key: request.get(key) for key in ("model", "reasoning_effort")}), flush=True)
        self.answer("text/event-stream", chunks(request.get("model")))


if __name__ == "__main__":
    if len(sys.argv) != 2 or not Path(sys.argv[1]).is_dir():
        sys.exit(__doc__)
    server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    print(json.dumps(profile(server.server_port, Path(sys.argv[1]).resolve())), flush=True)
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        pass
