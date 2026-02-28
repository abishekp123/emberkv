#!/usr/bin/env bash
set -euo pipefail
repo_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
test_dir="$(mktemp -d "${TMPDIR:-/tmp}/emberkv-ui-test.XXXXXX")"
child_pid=""
cleanup() {
  if [[ -n "$child_pid" ]]; then
    kill -TERM "$child_pid" 2>/dev/null || true
    wait "$child_pid" 2>/dev/null || true
  fi
  rm -rf -- "$test_dir"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
cd "$repo_dir"
go build -o "$test_dir/studio" ./cmd/emberkv-studio
"$test_dir/studio" -addr 127.0.0.1:8097 -dir "$test_dir/database" &
child_pid=$!
wait "$child_pid"
