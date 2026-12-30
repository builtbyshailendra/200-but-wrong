#!/usr/bin/env bash
# Two releases on a model in vLLM. The first allows only 20 tokens for an answer and has to go back. The second
# changes nothing that matters and has to be shipped.
#
#   vllm serve HuggingFaceTB/SmolLM2-135M-Instruct
#   PROGRAM=./200-but-wrong bash examples/vllm/run.sh
set -euo pipefail
source "$(dirname "$0")/../release.sh"
url=${VLLM:-http://127.0.0.1:8000}/v1
model=${MODEL:-HuggingFaceTB/SmolLM2-135M-Instruct}

release vllm-cut-off "$url" "{\"model\": \"$model\"}" "{\"model\": \"$model\", \"max_tokens\": 20}" 1
release vllm-same "$url" "{\"model\": \"$model\"}" "{\"model\": \"$model\", \"top_p\": 0.99}" 0
