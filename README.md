# 200 but wrong

**Release a new prompt or a new model with a budget for wrong answers.**

An AI change can break your product without a single error. Every request still gets a `200 OK`, the latency is fine, and the answers are wrong more often than before. This program sits between your code and the model. It gives some of the conversations to the new version, keeps count of the extra wrong answers that this costs, and ends the release by itself: ship it, or go back.

You say how many extra wrong answers you can live with. It doesn't spend more.

**[Try it in your browser](https://builtbyshailendra.github.io/200-but-wrong/)**, with 109 real models and their real mistakes.

[![Two versions answer the same question with 200 OK. One of them calculates with 600% instead of 6%.](docs/page.png)](https://builtbyshailendra.github.io/200-but-wrong/)

## Try it on your computer

You need Docker, but no key: the model is a small one that runs on your processor.

```
docker network create try
docker run -d --network try --name model ghcr.io/builtbyshailendra/receipt-please
docker run --network try -p 8200:8200 ghcr.io/builtbyshailendra/200-but-wrong serve \
  --listen :8200 --old http://model:8080/v1 --new-body '{"max_tokens": 20}'
```

Somebody wants to save money here and allows only 20 tokens for an answer. Now ask questions at `http://127.0.0.1:8200/v1`, as any program for OpenAI's chat API does. [`test/ask.py`](test/ask.py) does it for you: `python3 test/ask.py http://127.0.0.1:8200`. The release is over after some 40 questions:

```
Go back: after 40 conversations, 19 of them with the new version, it's clear that the new version is worse.
```

Open <http://127.0.0.1:8200> to watch it. There are ready-made programs for Linux, macOS and Windows under [Releases](https://github.com/builtbyshailendra/200-but-wrong/releases), or build your own with `go build`. It has no dependencies.

## Does it work better than the usual ways?

I needed releases where the truth is known. The [Berkeley Function-Calling Leaderboard](https://gorilla.cs.berkeley.edu/leaderboard.html) publishes which of 4,441 questions each of 109 models got right. So I took the 76 models that get at least 60% right, and released each of them as the successor of each other one, three times: 17,100 releases for each method.

| How to release | Sent back, although as good as the old one or better | Shipped, although more than 5 in 100 worse | Extra wrong answers from a version that is that bad | in the worst case | Conversations until a good one is shipped |
| --- | --: | --: | --: | --: | --: |
| Steps of 5%, 25% and 50% with 500 conversations each. Stop if the new version is 5 in 100 worse in a step | 16.0% | 2.6% | 8 | 58 | 1,500 |
| The same steps, with 1,000 conversations each | 7.5% | 1.7% | 12 | 92 | 3,000 |
| Half and half, with a t-test after every answer. Stop as soon as p < 5% | 6.3% | 7.8% | 10 | 78 | 112 |
| Half and half, with one t-test at the end, planned with 90% power | 0.7% | 0.4% | 126 | 255 | 3,076 |
| **This program, with a budget of 100** | **0.7%** | **0.1%** | **30** | **94** | **616** |
| **The same, if it knows the kind of each question** | **0.3%** | **0.1%** | **28** | **107** | **510** |

An alarm on error rates isn't in the table. It would ship everything.

What the table also shows: the steps cost less when a version is bad, because they give up at the first bad sign. The price is that one in six good versions goes back. And if a version is only a little worse, this program needs patience: the release in the middle took 5,111 conversations, because the difference is hard to see. `200-but-wrong study --repeat 3` prints all of it.

The checker of that test is strict. Some answers that it calls wrong would do no harm in real life. For the comparison that doesn't matter: all methods see the same scores.

## What counts as wrong

Without any help, it finds what a program can find:

- the answer is empty, cut off, filtered or refused, or the stream breaks off
- the request asked for JSON, and the answer isn't JSON or doesn't fit the schema
- the answer calls a tool that doesn't exist, or with arguments that don't fit
- the new version returns an error or can't be reached. The old one then answers instead, and your users don't notice

For everything else, somebody has to say how good an answer is, from 0 to 1:

- **a judge**: `--judge http://...` gets each question and answer, and replies `{"score": 0.5}`. [`examples/judge.py`](examples/judge.py) asks another model. If the judge fails, the budget takes the answer for wrong.
- **your program or your users**: `POST /scores` with `{"id": "...", "score": 0}`, where the id is that of the answer. `--wait 10m` leaves time for it. No news is good news, unless you say `--no-news unknown`.

Two headers help. `X-Conversation` keeps all turns of a conversation with the same version, and the worst turn counts. `X-Kind` says what a question is about. With that, the release needs fewer conversations.

## What budget do I need?

Ask before you start. `200-but-wrong plan --right 0.9 --budget 100` plays 1,000 releases of versions that are better, as good, or worse:

```
If the new version is        it is shipped    it takes              it causes
5 in 100 better              100.0%          339 conversations   9 fewer wrong answers
as good                       99.4%         1233 conversations   0 extra wrong answers
2.5 in 100 worse              39.8%         3173 conversations   30 extra wrong answers
5 in 100 worse                 2.0%         1774 conversations   37 extra wrong answers
10 in 100 worse                0.0%          598 conversations   26 extra wrong answers
20 in 100 worse                0.0%          240 conversations   18 extra wrong answers

If it is as good, but the budget is
25                            51.0%         1280 conversations
50                            88.4%         1576 conversations
100                           99.4%         1233 conversations
```

A small budget doesn't let a bad version through. It sends good ones back, because there isn't enough left to prove that they are good.

## In your pipeline

It fits in front of Ollama, LiteLLM and vLLM. [examples](examples) shows each of them, with the commands and how long they took on GitHub's machines.

`200-but-wrong wait http://...` waits for the verdict. It returns 0 for ship, 1 for go back and 2 when there is no verdict (a wrong address, a typo, or no answer for `--give-up`, 5 minutes by default), so the next step of a deployment can depend on it, and a broken step never looks like a verdict. `--tell` sends the verdict to Slack. `/metrics` is for Prometheus, `/release` is JSON, and `POST /stop` ends the release by hand. With `--log`, a restarted server goes on where it was.

The two versions can differ in anything: `--new` is another address, `--new-body` sets fields like the model or the temperature, and `--new-prompt` is a file with another system prompt. There are the same options for `--old`. Keys come from the caller, or from `OLD_KEY` and `NEW_KEY`. If you set `OPERATOR_KEY`, only its owner can send scores or stop the release.

## How it works

For each conversation, it throws a coin. The new version gets it with a chance of `share`. Later comes the score, from 0 to 1. How many extra wrong answers did it cost that this conversation *could* go to the new version? On average `share × (old score − new score)`, but only one of the two scores is known. This number has the same average:

```
new version:   guess − score
old version:   (score − guess) × share / (1 − share)
```

The guess is the average score so far, for this kind of question. It can be bad. That makes the range wider, but not wrong. All that the average needs is that the coin was fair.

Add these numbers up, and you have the best guess at the cost. The [range around it](internal/budget/bound.go) comes from a game that nobody can win for long: if the truth were outside of the range, somebody who bets against the numbers would have made 20 times the stake. In a fair game, that ever happens with a chance of at most 1 in 20. *Ever* is the point. You can look at the range after every answer, and stop when you like.

Then there are three rules:

1. **Ship** when the high end of the range is below the margin, 5 in 100 if you don't say otherwise.
2. **Go back** when the low end is above zero, or when the rest of the budget can't be enough any more.
3. **The high end never goes above the budget.** Answers without a score count as wrong. So if the scores are late, the new version gets fewer conversations, and if they stop, it gets none.

As long as rule 3 allows it, the share is as large as it can be while a version that is as good as the old one still proves itself in 5 of 6 cases. That lies between 20% and 50%.

None of this assumes that the conversations are alike, that they don't depend on each other, or that they stay the same while the share goes up. Say the share goes from 5% to 50% in the evening, and the evening's questions are harder. Then most of the new version's questions were hard ones, and a comparison of the two averages blames it for that. This doesn't.

## What I checked

- **The range is right.** Eight kinds of traffic try to fool it: harder at night, harder whenever the share is high, turning bad after a good start, worse whenever the book thinks it's better. In each of them, the truth was outside of the range at any moment in less than 2% of the releases. 5% on each side are allowed.
- **Three programs agree.** The rules exist in [Go](internal/budget/budget.go) for the server, in [JavaScript](docs/book.js) for the page, and in [Python](check.py) for you. All three go through the same releases with late and lost scores and get the same numbers.
- **You can check your own release.** `python3 check.py release.jsonl` works out everything again from the coins and the scores in the log.
- **It runs with a real model.** On every change, GitHub releases two versions of SmolLM2: one that cuts its answers off, which has to go back, and one with a harmless change, which has to be shipped.
- **It runs with Ollama, LiteLLM and vLLM.** On every change and once a week, GitHub starts each of them and runs a bad and a harmless release through it. See [examples](examples).

## What it can't do

- It only knows what the scores say. If your judge doesn't see a mistake, the budget doesn't either. Let it judge some answers that you have judged yourself first.
- It counts mistakes, and it doesn't weigh them. If a single wrong answer can do great harm, don't put it in a budget. Make it impossible.
- The budget is about the average over all ways in which the coins can fall. In 3 of the 34,200 releases in the last two rows of the table, they fell so badly that there were 102, 104 and 107 extra wrong answers.
- After it is shipped, nobody compares any more. If the world changes then, you need something else to notice.
- One server handles one release. There is no cluster.

## Who had the ideas

The parts are not new, and I haven't found them put together like this for the answers of a model.

- A budget for a release, and a share that depends on what is left of it: [Li, Mao and Bojinov, 2023](https://arxiv.org/abs/2305.09626). Theirs needs a model of the outcomes, and works in batches.
- Ranges that only rely on the coin: [Ham, Bojinov, Lindon and Tingley, 2022](https://arxiv.org/abs/2210.08639).
- Ranges that are right at every moment: [Howard, Ramdas, McAuliffe and Sekhon, 2021](https://doi.org/10.1214/20-AOS1991). The inequality behind mine is from [Fan, Grama and Liu, 2015](https://doi.org/10.1214/EJP.v20-3496).
- Sequential tests for software releases: [Uber, 2019](https://arxiv.org/abs/1905.10493) and [Netflix, 2022](https://arxiv.org/abs/2205.14762).

## Licence

The code is under the [MIT licence](LICENSE). [`docs/answers.txt`](docs/answers.txt) and the examples in [`docs/releases.js`](docs/releases.js) are made from [HuanzhiMao/BFCL-Result](https://github.com/HuanzhiMao/BFCL-Result), results of 16 December 2025, [Apache License 2.0](answers/LICENSE). [`answers/extract.py`](answers/extract.py) shows how. The fonts are Andika and Courier Prime, under the [SIL Open Font License](docs/fonts-license.txt).
