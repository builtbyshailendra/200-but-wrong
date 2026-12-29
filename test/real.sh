#!/usr/bin/env bash
# Two releases on a real language model, SmolLM2. One wants to save money and cuts the answers off, the other one changes
# nothing that matters. It takes about three minutes.
#
#   bash test/real.sh ./200-but-wrong ./receipt-please
set -euo pipefail
program=$(realpath "$1") server=$(realpath "$2") here=$(realpath "$(dirname "$0")")
folder=$(mktemp -d)
trap 'kill $(jobs -p) 2>/dev/null || true' EXIT

"$server" serve --folder "$folder" --listen 127.0.0.1:8080 > "$folder/model.log" 2>&1 &
for _ in $(seq 120); do curl -sf 127.0.0.1:8080/healthz > /dev/null && break; sleep 1; done

release() { # name, what changes, the exit code that wait should have
  "$program" serve --old http://127.0.0.1:8080/v1 --new-body "$2" --margin 0.25 --log "$folder/$1.jsonl" --listen 127.0.0.1:8200 &
  local proxy=$!
  python3 "$here/ask.py" http://127.0.0.1:8200
  local code=0
  "$program" wait http://127.0.0.1:8200 || code=$?
  kill $proxy && wait $proxy || true
  python3 "$here/../check.py" "$folder/$1.jsonl"
  [ "$code" = "$3" ] || { echo "The release $1 ended with $code and not with $3"; exit 1; }
}

release cut-off '{"max_tokens": 20}' 1
release same '{"top_p": 0.99}' 0
