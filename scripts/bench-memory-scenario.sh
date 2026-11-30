#!/usr/bin/env bash
# Hands-free memory and cold-start benchmark (ticket #16), for a REAL GPU session.
# Same cache and thresholds as scripts/bench-memory.sh, but the app drives itself
# (ui.WithScenario: opens threads and scrolls them), so nothing sends mouse events
# and it can run on the desktop you are logged in to. A window opens on that
# display for a minute or so; do not close it. It reports whether the process
# used a hardware DRI device or software rendering, which decides how to read the PSS.
#
# Environment:
#   BENCH_DISPLAY=current   current ($DISPLAY, real GPU if the session has one) or xvfb
#   BENCH_RUNS=3  BENCH_IDLE_SECS=600  BENCH_THREADS=10  BENCH_SCROLLS=4
#   BENCH_CONVS=200  BENCH_MESSAGES=2000  BENCH_OUT=bench-results/scenario
# Needs: xdotool (window lookup only), and xvfb-run for BENCH_DISPLAY=xvfb.
set -euo pipefail

SELF=$(realpath "$0")
cd "$(dirname "$SELF")/.."
RUNS=${BENCH_RUNS:-3}
IDLE_SECS=${BENCH_IDLE_SECS:-600}
MODE=${BENCH_DISPLAY:-current}
THREADS=${BENCH_THREADS:-10}
SCROLLS=${BENCH_SCROLLS:-4}
CONVS=${BENCH_CONVS:-200}
MESSAGES=${BENCH_MESSAGES:-2000}
OUT=${BENCH_OUT:-bench-results/scenario}
BIN=${BENCH_BIN:-bin/membench}
LDFLAGS=${BENCH_LDFLAGS:-}   # e.g. the list-photos build of #21; BENCH_PHOTOS=1 seeds one photo per conversation
TIMEOUT_MS=60000

CUR_PID=""
CUR_DIR=""
cleanup() {
  [ -n "$CUR_PID" ] && kill "$CUR_PID" 2>/dev/null
  [ -n "$CUR_DIR" ] && rm -rf "$CUR_DIR"
  CUR_PID=""; CUR_DIR=""
  return 0
}
trap cleanup EXIT
trap 'exit 130' INT TERM

need() { command -v "$1" >/dev/null || { echo "bench-memory-scenario: missing tool: $1" >&2; exit 2; }; }
now_ms() { echo $(( $(date +%s%N) / 1000000 )); }

SAMPLE_PSS=0 SAMPLE_ANON=0 SAMPLE_FILE=0
sample() {
  local out
  out=$(awk '/^Pss:/{p=$2} /^Pss_Anon:/{a=$2} /^Pss_File:/{f=$2} END{print p, a, f}' "/proc/$1/smaps_rollup" 2>/dev/null) || out=""
  case $out in ''|' '*) echo "app died, see $OUT/run$RUN_NO.stderr" >&2; return 1;; esac
  read -r SAMPLE_PSS SAMPLE_ANON SAMPLE_FILE <<<"$out"
}

inner() {
  RUN_NO=$1
  local run=$1 dir pid t0 t_map t_done wid idle0 loaded idle renderer
  dir=$(mktemp -d "${TMPDIR:-/tmp}/membench-XXXXXX"); chmod 700 "$dir"
  CUR_DIR=$dir
  "$BIN" seed -dir "$dir" -convs "$CONVS" -messages "$MESSAGES" ${BENCH_PHOTOS:+-photos}
  sync
  t0=$(now_ms)
  "$BIN" run -dir "$dir" -threads "$THREADS" -scrolls "$SCROLLS" >/dev/null 2>"$OUT/run$run.stderr" &
  pid=$!; CUR_PID=$pid
  wid=""
  while [ -z "$wid" ]; do
    wid=$(xdotool search --onlyvisible --pid "$pid" --name '^Messages$' 2>/dev/null | head -1 || true)
    [ $(( $(now_ms) - t0 )) -gt $TIMEOUT_MS ] && { echo "no window" >&2; return 1; }
    kill -0 "$pid" 2>/dev/null || { echo "app exited early, see $OUT/run$run.stderr" >&2; return 1; }
    sleep 0.02
  done
  t_map=$(( $(now_ms) - t0 ))
  sleep 5; sample "$pid"; idle0=$SAMPLE_PSS
  while ! grep -q '^scenario: ' "$OUT/run$run.stderr"; do
    [ $(( $(now_ms) - t0 )) -gt $(( TIMEOUT_MS * 3 )) ] && { echo "scenario never finished" >&2; return 1; }
    kill -0 "$pid" 2>/dev/null || { echo "app exited early" >&2; return 1; }
    sleep 0.5
  done
  grep -q '^scenario: done' "$OUT/run$run.stderr" || { echo "scenario failed: $(grep '^scenario: ' "$OUT/run$run.stderr")" >&2; return 1; }
  t_done=$(( $(now_ms) - t0 ))
  sleep 3; sample "$pid"; loaded=$SAMPLE_PSS
  sleep "$IDLE_SECS"; sample "$pid"; idle=$SAMPLE_PSS
  # hardware rendering iff the process holds a DRI device (an AMD driver also loads
  # libLLVM, so that library says nothing); llvmpipe under Xvfb opens none
  renderer=software
  local fd
  for fd in "/proc/$pid"/fd/*; do
    case $(readlink "$fd" 2>/dev/null) in /dev/dri/*) renderer=hardware-dri; break;; esac
  done
  # run, map_ms, idle0, scenario_ms, loaded, idle, idle_anon, idle_file, renderer  (kB)
  printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' \
    "$run" "$t_map" "$idle0" "$t_done" "$loaded" "$idle" "$SAMPLE_ANON" "$SAMPLE_FILE" "$renderer"
  cleanup
}

median() { cut -f"$1" "$2" | sort -n | awk '{v[NR]=$1} END{print v[int((NR+1)/2)]}'; }

report() {
  local f=$1
  echo "runs: $(wc -l <"$f")  display: $MODE ($DISPLAY)  threads: $THREADS x $SCROLLS scrolls  idle wait: ${IDLE_SECS}s  (median)"
  echo "renderer seen             : $(cut -f9 "$f" | sort | uniq -c | tr -s ' ' | tr '\n' ';')"
  printf 'window mapped             : %6s ms\n' "$(median 2 "$f")"
  printf 'PSS 5 s after window      : %6s MB\n' "$(( $(median 3 "$f") / 1024 ))"
  printf 'scenario took             : %6s ms   (includes the 5 s settle)\n' "$(median 4 "$f")"
  printf 'PSS after scenario        : %6s MB   (target 150)\n' "$(( $(median 5 "$f") / 1024 ))"
  printf 'PSS after idle            : %6s MB   (target 120)\n' "$(( $(median 6 "$f") / 1024 ))"
  printf '  of which anonymous      : %6s MB\n' "$(( $(median 7 "$f") / 1024 ))"
  printf '  of which file-backed    : %6s MB\n' "$(( $(median 8 "$f") / 1024 ))"
}

main() {
  need xdotool
  mkdir -p "$OUT"
  go build -ldflags "$LDFLAGS" -o "$BIN" ./tools/membench
  if [ "$MODE" = xvfb ] && [ -z "${BENCH_INNER:-}" ]; then
    need xvfb-run
    BENCH_INNER=1 LIBGL_ALWAYS_SOFTWARE=1 exec xvfb-run -a -s "-screen 0 1280x800x24" "$SELF"
  fi
  : "${DISPLAY:?no DISPLAY: run inside a graphical session, or BENCH_DISPLAY=xvfb}"
  local results="$OUT/results.tsv"; : >"$results"
  local r
  for r in $(seq 1 "$RUNS"); do
    echo "run $r/$RUNS ..." >&2
    inner "$r" >>"$results"
  done
  report "$results" | tee "$OUT/report.txt"
}

main "$@"
