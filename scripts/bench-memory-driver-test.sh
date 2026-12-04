#!/usr/bin/env bash
# Selector validation must fail before artifact copying, building or GUI work.
set -euo pipefail

script=$(realpath "$(dirname "$0")/bench-memory.sh")
check_rejected() {
  local label=$1 expected=$2 output status=0
  shift 2
  output=$(env "$@" bash "$script" 2>&1) || status=$?
  if [ "$status" -ne 2 ] || [[ $output != *"$expected"* ]]; then
    echo "$label selector gate failed: status=$status output=$output" >&2
    exit 1
  fi
}

check_rejected missing 'BENCH_DRIVER must explicitly be mouse or programmatic' -u BENCH_DRIVER BENCH_ARTIFACT_ONLY=0
check_rejected unknown 'BENCH_DRIVER must explicitly be mouse or programmatic' BENCH_DRIVER=automatic BENCH_ARTIFACT_ONLY=0
check_rejected no_artifact 'accepted workload requires artifact-only' BENCH_DRIVER=programmatic BENCH_ARTIFACT_ONLY=0
echo 'bench-memory explicit driver gate: OK'
