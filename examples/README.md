# With Ollama, LiteLLM or vLLM

200-but-wrong speaks OpenAI's chat API on both sides, so it fits in front of what you already run. Your program talks to `http://127.0.0.1:8200/v1` instead of the model. Nothing else changes.

Each example below runs two releases. The first one is a bad change and has to go back. The second one changes nothing that matters and has to be shipped. GitHub runs all three on its free machines, on every change and once a week, in [examples.yml](../.github/workflows/examples.yml). No graphics card is needed: the model is SmolLM2 with 135 million parameters, and it runs on the processor.

The times are from one run on GitHub's `ubuntu-24.04` machines, 30 December 2026. The model gives different answers each time, so the number of conversations that a release needs changes from run to run.

| | Start the model | Two releases | Bad change | Harmless change |
| --- | --: | --: | --- | --- |
| [Ollama](ollama/run.sh) 0.40.26 | 58 s | 170 s | went back after 78 conversations | shipped after 196 |
| [LiteLLM](litellm/run.sh) 1.116.0, with Ollama behind it | 75 s | 136 s | went back after 22 | shipped after 70 |
| [vLLM](vllm/run.sh) 0.29.0 on the processor | 175 s | 212 s | went back after 42 | shipped after 83 |

You need the program from [Releases](https://github.com/builtbyshailendra/200-but-wrong/releases) or `go build`, and Python 3. The scripts check every release afterwards with [check.py](../check.py), which needs `pip install scipy`. The program itself doesn't need Python.

## Ollama

Your model is already in Ollama. Release a change to it, for example a smaller limit on the length of answers:

```
200-but-wrong serve --old http://127.0.0.1:11434/v1 \
  --old-body '{"model": "llama3.2"}' --new-body '{"model": "llama3.2", "max_tokens": 20}'
```

Point your program at `http://127.0.0.1:8200/v1`. `200-but-wrong wait http://127.0.0.1:8200` ends with 0 when the change can be shipped, 1 when it has to go back, and 2 when it gets no verdict. To run the test from GitHub on your own computer:

```
ollama pull smollm2:135m
PROGRAM=./200-but-wrong bash examples/ollama/run.sh
```

## LiteLLM

Each name in your LiteLLM config is a version. A release moves your callers from one name to the other:

```
OLD_KEY=sk-... NEW_KEY=sk-... 200-but-wrong serve --old http://127.0.0.1:4000/v1 \
  --old-body '{"model": "assistant"}' --new-body '{"model": "assistant-v2"}'
```

The keys are your LiteLLM keys. If your callers send their own key, leave out `OLD_KEY` and `NEW_KEY`, and the caller's key is passed on.

In the test, the bad change is a name whose model was never pulled. Every answer from it is an error, and the release goes back. Your callers don't notice: when the new version fails, the old one answers instead. To run it:

```
ollama pull smollm2:135m
LITELLM_MASTER_KEY=sk-1234 litellm --config examples/litellm/config.yaml
OLD_KEY=sk-1234 NEW_KEY=sk-1234 PROGRAM=./200-but-wrong bash examples/litellm/run.sh
```

Two things I found:

- LiteLLM 1.116.0 doesn't start with this config unless `LITELLM_MASTER_KEY` is set.
- `max_tokens: 20` in the `litellm_params` of a name didn't win over the `max_tokens` that the caller sent. I tried it once, with LiteLLM 1.116.0. If you want to release such a change, set it with `--new-body` instead.

## vLLM

```
200-but-wrong serve --old http://127.0.0.1:8000/v1 \
  --old-body '{"model": "your/model"}' --new-body '{"model": "your/model", "max_tokens": 20}'
```

If the new version is another model, start it on another port and give it with `--new`. To run the test from GitHub:

```
docker run --network host --shm-size 4g -e VLLM_CPU_KVCACHE_SPACE=2 public.ecr.aws/q9t5s3a7/vllm-cpu-release-repo:v0.29.0 \
  --model HuggingFaceTB/SmolLM2-135M-Instruct --dtype float32 --max-model-len 2048
PROGRAM=./200-but-wrong bash examples/vllm/run.sh
```

That image runs vLLM on the processor, so it's slow, but it needs no graphics card. On GitHub, downloading and starting it took almost three minutes.

## What these tests can't show

- Every score comes from what a program can check by itself: here, answers that were cut off or errors. Whether an answer is true needs a judge, like [judge.py](judge.py). These tests have none.
- The model is tiny. The tests show that the pieces fit together, not how good a release of your model would be.
- Each release here is shipped or sent back after a few dozen conversations because the changes are large. A small change needs many more.
