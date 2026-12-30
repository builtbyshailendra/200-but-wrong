#!/usr/bin/env bash
# Two releases on a model in Ollama. The first allows only 20 tokens for an answer and has to go back. The second
# changes nothing that matters and has to be shipped.
#
#   ollama pull smollm2:135m
#   PROGRAM=./200-but-wrong bash examples/ollama/run.sh
set -euo pipefail
source "$(dirname "$0")/../release.sh"
url=${OLLAMA:-http://127.0.0.1:11434}/v1
model=${MODEL:-smollm2:135m}

release ollama-cut-off "$url" "{\"model\": \"$model\"}" "{\"model\": \"$model\", \"max_tokens\": 20}" 1
release ollama-same "$url" "{\"model\": \"$model\"}" "{\"model\": \"$model\", \"top_p\": 0.99}" 0
