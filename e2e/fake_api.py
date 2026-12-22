# Stands in for the model API inside the sandbox, so that claude runs without a
# login: it answers "Hello." to everything. It also points claude at itself.
import json, os, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

path = os.path.join(os.environ.get("CLAUDE_CONFIG_DIR") or os.path.expanduser("~/.claude"), "settings.json")
settings = json.load(open(path)) if os.path.exists(path) else {}
settings.setdefault("env", {}).update(
    ANTHROPIC_BASE_URL="http://127.0.0.1:8099", ANTHROPIC_API_KEY="fake", NO_PROXY="127.0.0.1", no_proxy="127.0.0.1")
os.makedirs(os.path.dirname(path), exist_ok=True)
json.dump(settings, open(path, "w"))


class API(BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def do_GET(self):
        self.send_response(200)
        self.end_headers()

    do_HEAD = do_GET

    def do_POST(self):
        ask = json.loads(self.rfile.read(int(self.headers.get("content-length", 0))) or "{}")
        time.sleep(2)  # jm run wants the process to stay for a moment
        text = {"type": "text", "text": "Hello."}
        msg = {"id": "msg_1", "type": "message", "role": "assistant", "model": "fake", "content": [], "stop_reason": None,
               "stop_sequence": None, "usage": {"input_tokens": 1, "output_tokens": 1}}
        end = {"stop_reason": "end_turn", "stop_sequence": None}
        self.send_response(200)
        self.send_header("content-type", "text/event-stream" if ask.get("stream") else "application/json")
        self.end_headers()
        if not ask.get("stream"):
            self.wfile.write(json.dumps({**msg, **end, "content": [text], "input_tokens": 1}).encode())
            return
        for kind, data in [
            ("message_start", {"message": msg}),
            ("content_block_start", {"index": 0, "content_block": {"type": "text", "text": ""}}),
            ("content_block_delta", {"index": 0, "delta": {"type": "text_delta", "text": "Hello."}}),
            ("content_block_stop", {"index": 0}),
            ("message_delta", {"delta": end, "usage": {"output_tokens": 2}}),
            ("message_stop", {}),
        ]:
            self.wfile.write(f"event: {kind}\ndata: {json.dumps({'type': kind, **data})}\n\n".encode())


ThreadingHTTPServer(("127.0.0.1", 8099), API).serve_forever()
