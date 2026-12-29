"""Works out a release again from its log, without any code of the server.

    pip install scipy
    python3 check.py release.jsonl

The server wrote down each coin and each score. This program uses them to see whether every conversation went where the
coin said, whether the range of extra wrong answers is right, and whether the verdict follows from it.
"""
import functools
import json
import math
import sys

import numpy as np
from scipy.optimize import brentq
from scipy.special import logsumexp

STEP = 0.7 * 0.65 ** np.arange(8)


@functools.lru_cache(maxsize=4)
def reach(squares, sure):
    """The d for which the average of exp(step * d - cost(step) * squares) over the steps is 1 / (1 - sure)."""
    exponent = lambda d: logsumexp(STEP * d + (np.log1p(-STEP) + STEP) * squares) - np.log(8) + np.log(1 - sure)
    return brentq(exponent, 0, 100 + 10 * squares, xtol=1e-12, rtol=1e-14)


def check(path):
    lines = [json.loads(line) for line in open(path)]
    rules = lines[0]["rules"]
    said = next((line for line in lines if "verdict" in line), {"verdict": "", "settled": math.inf})
    order, scores, waiting, settled = [], {}, 0.0, 0
    low = high = sent = high_sum = high_squares = low_sum = low_squares = 0.0
    overall, kinds = [0.0, 0], {}
    for line in lines[1:]:
        if "coin" in line:
            number, share, kind = line["n"], line["share"], line.get("kind", "")
            assert number == len(order) and line["new"] == (line["coin"] < share), f"conversation {number} went to the wrong version"
            waiting += share
            assert high + waiting <= rules["budget"] + 1e-6, f"after conversation {number}, there can be {high + waiting} extra wrong answers"
            right, n = kinds.setdefault(kind, [0.0, 0])
            guess = (right + 5 * (overall[0] + 0.5) / (overall[1] + 1)) / (n + 5)
            order.append((share, guess, line["new"], kind))
        elif "score" in line:
            scores.setdefault(line["n"], (0, 1) if line.get("lost") else (line["score"], line["score"]))
        while settled in scores and settled < said["settled"]:  # in the order in which they came
            worst, best = scores[settled]
            share, guess, to_new, kind = order[settled]
            more, less = (guess - worst, guess - best) if to_new else ((best - guess) * share / (1 - share), (worst - guess) * share / (1 - share))
            high_sum, high_squares = high_sum + more, high_squares + more**2
            low_sum, low_squares = low_sum + less, low_squares + less**2
            sent, waiting, settled = sent + share, waiting - share, settled + 1
            high = min(high + share, high_sum + reach(high_squares, rules["sure"]))
            low = max(low - share, low_sum - reach(low_squares, rules["sure"]))
            for tally in (overall, kinds[kind]):
                tally[0] += (worst + best) / 2
                tally[1] += 1
            verdict = "ship" if high <= rules["margin"] * sent else "worse" if low > 0 else ""
            expected = said["verdict"] if settled == said["settled"] and said["verdict"] in ("ship", "worse") else ""
            assert verdict == expected, f"after {settled} conversations, the verdict should be {verdict or 'open'}, and the server says {expected or 'open'}"
    return settled, low, high, said["verdict"]


if __name__ == "__main__":
    for path in sys.argv[1:]:
        settled, low, high, said = check(path)
        print(f"{settled} conversations: from {low:.6f} to {high:.6f} extra wrong answers. The verdict is {said or 'not there yet'}, and that is right.")
