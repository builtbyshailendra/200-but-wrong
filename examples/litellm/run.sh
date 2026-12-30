#!/usr/bin/env bash
# Two releases through a LiteLLM proxy. Each one moves your callers from the name `assistant` to another name.
# `assistant-missing` points at a model that isn't there, so every answer from it is an error: it has to go back,
# and your callers still get answers from the old name. `assistant-v2` changes nothing that matters and has to be shipped.
#
#   LITELLM_MASTER_KEY=sk-... litellm --config examples/litellm/config.yaml
#   OLD_KEY=sk-... NEW_KEY=sk-... PROGRAM=./200-but-wrong bash examples/litellm/run.sh
set -euo pipefail
source "$(dirname "$0")/../release.sh"
url=${LITELLM:-http://127.0.0.1:4000}/v1

release litellm-missing "$url" '{"model": "assistant"}' '{"model": "assistant-missing"}' 1
release litellm-same "$url" '{"model": "assistant"}' '{"model": "assistant-v2"}' 0
