#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 1 ]]; then
  echo "usage: $0 ARCHIVE" >&2
  exit 2
fi
archive="$1"
name="$(basename -- "$archive" .tar.gz)"
work="$(mktemp -d)"
studio_pid=""
cleanup() {
  if [[ -n "$studio_pid" ]]; then
    kill -TERM "$studio_pid" 2>/dev/null || true
    wait "$studio_pid" 2>/dev/null || true
  fi
  rm -rf -- "$work"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

tar -xzf "$archive" -C "$work"
cd "$work/$name"
./emberkv -dir "$work/db" -cmd set -key release:smoke -value persisted
[[ "$(./emberkv -dir "$work/db" -cmd get -key release:smoke)" == persisted ]]

# Use an OS-assigned loopback port and the database written by the CLI.
./emberkv-studio -dir "$work/db" -addr 127.0.0.1:0 > "$work/studio.log" 2>&1 &
studio_pid=$!
url=""
for ((attempt = 0; attempt < 50; attempt++)); do
  url="$(sed -n 's/.*EmberKV Studio: \(http:[^ ]*\) .*/\1/p' "$work/studio.log")"
  [[ -n "$url" ]] && break
  kill -0 "$studio_pid" 2>/dev/null || break
  sleep 0.1
done
if [[ -z "$url" ]]; then
  cat "$work/studio.log" >&2
  exit 1
fi

index="$(curl --fail --silent --show-error --max-time 5 "$url/")"
asset="$(printf '%s\n' "$index" | sed -n 's/.*src="\(\/assets\/[^"]*\.js\)".*/\1/p')"
[[ -n "$asset" ]]
curl --fail --silent --show-error --max-time 5 "$url$asset" -o /dev/null
record="$(curl --fail --silent --show-error --max-time 5 "$url/api/read" \
  -H 'Content-Type: application/json' \
  -d '{"key":{"encoding":"text","data":"release:smoke"}}')"
[[ "$record" == *'"data":"cGVyc2lzdGVk"'* ]]

kill -TERM "$studio_pid"
wait "$studio_pid"
studio_pid=""
echo "$name passed native CLI persistence and Studio HTTP/embedded-asset checks."
