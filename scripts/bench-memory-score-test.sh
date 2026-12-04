#!/usr/bin/env bash
set -euo pipefail

source "$(dirname "$0")/bench-memory-proof.sh"
source "$(dirname "$0")/bench-memory-score.sh"

out=$(mktemp -d)
trap 'rm -rf -- "$out"' EXIT
chmod 0700 "$out"
mkdir -p "$out/proc/123/fd" "$out/proc/124/fd" "$out/dri"
ln -s /dev/null "$out/dri/renderD128"
ln -s "$out/dri/renderD128" "$out/proc/123/fd/7"
[ "$(proof_process_dri_fd 123 "$out/proc" "$out/dri")" = renderD128 ] || { echo 'missed process DRI fd' >&2; exit 1; }
if proof_process_dri_fd 124 "$out/proc" "$out/dri" >/dev/null; then
  echo 'accepted another process DRI fd' >&2
  exit 1
fi
ln -s "$out/dri/not-a-render-node" "$out/proc/124/fd/7"
: >"$out/dri/not-a-render-node"
if proof_process_dri_fd 124 "$out/proc" "$out/dri" >/dev/null; then
  echo 'accepted a non-DRI or regular fd' >&2
  exit 1
fi
export BENCH_CANDIDATE_SHA=0123456789012345678901234567890123456789
export BENCH_BIN_SHA256=0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
export RENDERER='AMD Radeon test DRI'
export DRIVER='4.6 Mesa test'
bench_hardware_renderer "$RENDERER"
for software in 'llvmpipe (LLVM 20)' 'softpipe' 'swrast' 'Software Rasterizer'; do
  if bench_hardware_renderer "$software"; then
    echo "accepted software renderer: $software" >&2
    exit 1
  fi
done
results="$out/results.tsv"

make_proof() {
  local run=$1 i
  cat >"$out/run$run-proof.txt" <<EOF
proof_status=passed
method_version=mouse-viewport-v2
seed_conversations=200
seed_messages_per_conversation=2000
list_frame=1
open_count=10
older_unique=1000
older_paged=1
older_ready=1
newer_unique=1000
newer_paged=1
newer_ready=1
idle_wait_ms=600000
display_mode=current
candidate_sha=$BENCH_CANDIDATE_SHA
binary_sha256=$BENCH_BIN_SHA256
renderer=$RENDERER
driver=$DRIVER
feature_flags=standard
process_dri_node=renderD128
paint_dri_fd=1
load_dri_fd=1
run=$run
paint_ms=1000
load_settled_kb=153600
idle_pss_kb=143360
EOF
  for ((i=0; i<10; i++)); do printf 'selection_index_%d=%d\n' "$i" "$i" >>"$out/run$run-proof.txt"; done
  chmod 0600 "$out/run$run-proof.txt"
}

for run in 1 2 3; do
  make_proof "$run"
  printf '%d\t100\t1000\t1\t1\t153600\t143360\t1\t1\t1\t1\t1\n' "$run" >>"$results"
done
bench_proof_score "$results" "$out"
export BENCH_DRIVER=programmatic
if bench_proof_score "$results" "$out" >/dev/null 2>&1; then
  echo 'mixed mouse proof into programmatic score' >&2
  exit 1
fi
for run in 1 2 3; do
  sed -i 's/method_version=mouse-viewport-v2/method_version=programmatic-viewport-v1/' "$out/run$run-proof.txt"
done
bench_proof_score "$results" "$out"
for run in 1 2 3; do
  sed -i 's/method_version=programmatic-viewport-v1/method_version=mouse-viewport-v2/' "$out/run$run-proof.txt"
done
export BENCH_DRIVER=mouse
[ "$(bench_absolute_verdict "$results")" = pass ] || { echo 'exact raw limits failed' >&2; exit 1; }
sed -i '2s/1000/1001/' "$results"
[ "$(bench_absolute_verdict "$results")" = pass ] || { echo 'one over-limit row changed median' >&2; exit 1; }
sed -i '3s/1000/1001/' "$results"
[ "$(bench_absolute_verdict "$results")" = fail ] || { echo 'over-limit median passed' >&2; exit 1; }
sed -i '2s/1001/1000/; 3s/1001/1000/' "$results"

fail_case() {
  local label=$1
  if bench_proof_score "$results" "$out" >/dev/null 2>&1; then
    echo "accepted invalid $label fixture" >&2
    exit 1
  fi
}

sed -i '$d' "$results"; fail_case 'two-row'
printf '3\t100\t1000\t1\t1\t153600\t143360\t1\t1\t1\t1\t1\n' >>"$results"
sed -i 's/older_unique=1000/older_unique=999/' "$out/run1-proof.txt"; fail_case '999-message'
sed -i 's/older_unique=999/older_unique=1000/' "$out/run1-proof.txt"
sed -i 's/idle_wait_ms=600000/idle_wait_ms=599000/' "$out/run1-proof.txt"; fail_case '599-second'
sed -i 's/idle_wait_ms=599000/idle_wait_ms=600000/' "$out/run1-proof.txt"
sed -i 's/selection_index_1=1/selection_index_1=0/' "$out/run1-proof.txt"; fail_case 'duplicate-open'
sed -i 's/selection_index_1=0/selection_index_1=1/' "$out/run1-proof.txt"
sed -i 's/newer_ready=1/newer_ready=0/' "$out/run1-proof.txt"; fail_case 'older-only'
sed -i 's/newer_ready=0/newer_ready=1/' "$out/run1-proof.txt"
sed -i 's/binary_sha256=/binary_sha256=bad/' "$out/run1-proof.txt"; fail_case 'artifact-mismatch'
PROOF_WAIT_STEPS=1
PROOF_POLL_DELAY=0
if proof_wait_progress "$out/run2-proof.txt" older_unique 1000; then
  echo 'accepted wheel burst without observed viewport progress' >&2
  exit 1
fi
echo 'bench-memory scoring fixtures: OK'
