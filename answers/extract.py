"""Turns the published results of the Berkeley Function-Calling Leaderboard into docs/answers.txt, one line for each model.

    git clone --depth 1 --filter=blob:none --no-checkout https://github.com/HuanzhiMao/BFCL-Result
    python3 answers/extract.py BFCL-Result > docs/answers.txt
"""
import json, re, subprocess, sys

DAY = "2025-12-16"
KINDS = """simple_python multiple parallel parallel_multiple irrelevance live_simple live_multiple live_parallel
live_parallel_multiple live_irrelevance live_relevance multi_turn_base multi_turn_miss_func multi_turn_miss_param
multi_turn_long_context simple_java simple_javascript""".split()

repo = sys.argv[1]
files = subprocess.run(["git", "-C", repo, "ls-tree", "-r", "HEAD", "--name-only", DAY], capture_output=True, text=True, check=True).stdout.split("\n")


def lines(path):
    text = subprocess.run(["git", "-C", repo, "show", "HEAD:" + path], capture_output=True, check=True).stdout.decode()
    return [json.loads(line) for line in text.split("\n") if line.strip()]


# A score file only names the questions that went wrong. The list of all questions comes from the answers of one model.
found = {(m[1], m[2], m[3]): f for f in files if (m := re.fullmatch(DAY + r"/(score|result)/([^/]+)/[^/]+/BFCL_v4_(\w+)_(?:score|result)\.json", f))}
questions = {k: [x["id"] for x in lines(found["result", "gpt-4.1-2025-04-14-FC", k])] for k in KINDS}

print("# Which questions did each model get right (1) and wrong (0)? The numbers in the first line say how many questions of each kind there are.")
print(f"# From the results of the Berkeley Function-Calling Leaderboard of {DAY}, github.com/HuanzhiMao/BFCL-Result, Apache License 2.0")
print("kinds", *(f"{k}:{len(q)}" for k, q in questions.items()))
for model in sorted({m for what, m, _ in found if what == "score"}):
    row = ""
    for k, ids in questions.items():
        summary, *wrong = lines(found["score", model, k])
        wrong = {x["id"] for x in wrong}
        assert wrong <= set(ids) and summary["total_count"] == len(ids) and summary["correct_count"] == len(ids) - len(wrong), (model, k)
        row += "".join("0" if q in wrong else "1" for q in ids)
    print(model, row)
