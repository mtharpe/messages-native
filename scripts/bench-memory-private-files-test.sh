#!/usr/bin/env bash
set -euo pipefail

source_script=$(realpath "$(dirname "$0")/bench-memory.sh")
tmp=$(mktemp -d)
chmod 0700 "$tmp"
mkdir -m 0700 "$tmp/out"
printf 'leave-canary-untouched\n' >"$tmp/canary"
printf '#!/bin/sh\nprintf executed >"$BENCH_TEST_EXECUTED"\n' >"$tmp/fake-binary"
chmod 0700 "$tmp/fake-binary"
export BENCH_OUT="$tmp/out" BENCH_BIN="$tmp/fake-binary" BENCH_TEST_EXECUTED="$tmp/executed"
sed '$d' "$source_script" >"$tmp/functions.sh"
source "$tmp/functions.sh"
source "$(dirname "$source_script")/bench-memory-proof.sh"
trap 'cleanup_all; rm -rf -- "$tmp"' EXIT

proof_start_results "$BENCH_OUT/results.tsv"
printf 'prior-valid-row\n' >"$BENCH_OUT/results.tsv"
if proof_start_results "$BENCH_OUT/results.tsv"; then
  echo 'repeat attempt accepted an existing results file' >&2
  exit 1
fi
[ "$(cat "$BENCH_OUT/results.tsv")" = prior-valid-row ] || {
  echo 'repeat attempt changed prior results' >&2
  exit 1
}
rm "$BENCH_OUT/results.tsv"

expect_early_failure() {
  local label=$1
  if inner 1 >/dev/null 2>"$tmp/error"; then
    echo "accepted unsafe $label path" >&2
    exit 1
  fi
  [ ! -e "$BENCH_TEST_EXECUTED" ] || { echo "binary executed for $label path" >&2; exit 1; }
  [ "$(cat "$tmp/canary")" = leave-canary-untouched ] || { echo "canary changed for $label path" >&2; exit 1; }
}

ln -s "$tmp/canary" "$BENCH_OUT/run1-proof.txt"
expect_early_failure proof_symlink
rm "$BENCH_OUT/run1-proof.txt"
ln -s "$tmp/canary" "$BENCH_OUT/run1-control.txt"
expect_early_failure control_symlink
rm "$BENCH_OUT/run1-proof.txt" "$BENCH_OUT/run1-control.txt"
proof_start_files "$BENCH_OUT/run1-proof.txt" "$BENCH_OUT/run1-control.txt"
[ "$(stat -c %a "$BENCH_OUT/run1-proof.txt")" = 600 ]
[ "$(stat -c %a "$BENCH_OUT/run1-control.txt")" = 600 ]
expect_early_failure existing_regular_file
echo 'bench-memory private files: OK'
