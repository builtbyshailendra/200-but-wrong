"""Asks short questions until the release has a verdict. Every caller has to get a 200."""
import concurrent.futures
import json
import random
import sys
import urllib.request

URL = sys.argv[1]
QUESTIONS = ["What is the capital of Italy?", "Say hello.", "Name a color.", "What is 2 plus 2?", "Is water wet?", "Name an animal.",
             "What is the largest planet?", "Who wrote Hamlet?", "What do bees make?", "Name a day of the week."]


def ask(number):
    body = {"messages": [{"role": "user", "content": random.choice(QUESTIONS)}], "max_tokens": 250, "temperature": 0.6}
    request = urllib.request.Request(URL + "/v1/chat/completions", json.dumps(body).encode(), {"Content-Type": "application/json"})
    with urllib.request.urlopen(request, timeout=300) as response:
        return response.status


def verdict():
    with urllib.request.urlopen(URL + "/release") as response:
        return json.load(response)["verdict"]


asked = 0
with concurrent.futures.ThreadPoolExecutor(8) as people:
    while not verdict() and asked < 3000:
        assert set(people.map(ask, range(40))) == {200}
        asked += 40
print(asked, "questions, and each one got an answer with status 200")
