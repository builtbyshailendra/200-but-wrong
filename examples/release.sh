#!/usr/bin/env bash
# Runs one release through 200-but-wrong and checks how it ends. The examples for Ollama, LiteLLM and vLLM use it.
#
#   release NAME OLD_URL OLD_BODY NEW_BODY EXIT_CODE
#
# EXIT_CODE is what `200-but-wrong wait` should return: 0 to ship, 1 to go back.
set -euo pipefail
here=$(realpath "$(dirname "${BASH_SOURCE[0]}")")
program=${PROGRAM:-200-but-wrong}
logs=${LOGS:-$(mktemp -d)}

release() {
  "$program" serve --old "$2" --old-body "$3" --new-body "$4" --margin 0.25 --log "$logs/$1.jsonl" --listen 127.0.0.1:8200 &
  local proxy=$!
  for _ in $(seq 30); do curl -sf 127.0.0.1:8200/release > /dev/null && break; sleep 1; done
  python3 "$here/../test/ask.py" http://127.0.0.1:8200
  local code=0
  "$program" wait http://127.0.0.1:8200 || code=$?
  kill $proxy && wait $proxy || true
  python3 "$here/../check.py" "$logs/$1.jsonl"
  [ "$code" = "$5" ] || { echo "The release $1 ended with $code and not with $5"; exit 1; }
  echo "The release $1 ended as it should, with $code."
}
