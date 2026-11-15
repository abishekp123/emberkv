#!/usr/bin/env bash
set -euo pipefail

# No input path is accepted: all fault injection stays inside this disposable dir.
if (( $# != 0 )); then
  echo "Usage: $0 (uses its own temporary directory)" >&2
  exit 2
fi
repo_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
demo_dir="$(mktemp -d "${TMPDIR:-/tmp}/emberkv-recovery.XXXXXX")"
trap 'rm -rf -- "$demo_dir"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
cd "$repo_dir"
go build -o "$demo_dir/emberkv" ./cmd/emberkv
cli="$demo_dir/emberkv"
db_dir="$demo_dir/db"

expect_value() {
  local actual
  actual="$("$cli" -dir "$db_dir" -cmd get -key "$1")"
  if [[ "$actual" != "$2" ]]; then
    echo "FAIL: $1 = '$actual', expected '$2'" >&2
    exit 1
  fi
}

"$cli" -dir "$db_dir" -cmd set -key original -value preserved
# Controlled truncated-tail fixture after a normal close, not a process crash.
# A valid partial magic/header prefix, not arbitrary corruption.
printf 'EMB' >> "$db_dir/emberkv.log"
expect_value original preserved
"$cli" -dir "$db_dir" -cmd set -key after-recovery -value durable
# Each CLI call reopens the database.
expect_value original preserved
expect_value after-recovery durable
"$cli" -dir "$db_dir" -cmd compact
expect_value after-recovery durable
echo "PASS (controlled tail fixture, not power loss): original data and a new post-recovery write survived repeated reopen and compaction."
