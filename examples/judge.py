"""A judge for 200-but-wrong. It asks another model if an answer is right.

    JUDGE_URL=https://api.openai.com/v1 JUDGE_MODEL=... JUDGE_KEY=... python3 examples/judge.py
    200-but-wrong serve --judge http://127.0.0.1:9000 ...

Before you trust it, let it judge some answers that you have judged yourself. A mistake that it doesn't see costs nothing
in your budget, but it does cost something in real life.
"""
import json
import os
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

PROMPT = """You check the work of an assistant. Below are a conversation and its next answer. The answer is wrong if anything \
in it is false, if it doesn't do what was asked, or if it uses a tool in the wrong way. Say only RIGHT or WRONG."""


def judge(request, answer):
    work = {"conversation": request["messages"], "tools": request.get("tools"), "answer": answer}
    body = {"model": os.environ["JUDGE_MODEL"], "messages": [{"role": "system", "content": PROMPT}, {"role": "user", "content": json.dumps(work)}]}
    headers = {"Content-Type": "application/json", "Authorization": "Bearer " + os.environ.get("JUDGE_KEY", "")}
    call = urllib.request.Request(os.environ["JUDGE_URL"] + "/chat/completions", json.dumps(body).encode(), headers)
    with urllib.request.urlopen(call, timeout=90) as response:
        said = json.load(response)["choices"][0]["message"]["content"].upper()
    if ("RIGHT" in said) == ("WRONG" in said):
        raise ValueError(f"The judge said {said!r}")
    return 1 if "RIGHT" in said else 0


class Handler(BaseHTTPRequestHandler):
    def do_POST(self):
        work = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        try:
            status, reply = 200, {"score": judge(work["request"], work["answer"])}
        except Exception as error:  # no score: the budget counts this answer as wrong, to be on the safe side
            status, reply = 502, {"error": str(error)}
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(json.dumps(reply).encode())


if __name__ == "__main__":
    ThreadingHTTPServer(("127.0.0.1", 9000), Handler).serve_forever()
