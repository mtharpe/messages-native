#!/usr/bin/env bash
# macOS memory and cold-start benchmark (ticket #24, docs/benchmarks.md).
# The macOS counterpart of scripts/bench-memory.sh; same scenario and accepted
# gates (load <= 150 MB, idle <= 140 MB, first paint <= 1 s); 120 MB idle is a
# stretch goal. It uses different memory instruments:
# Report-only: the script prints medians but does not fail when a threshold is exceeded.
#   memory   physical footprint (`footprint`, `vmmap -summary`), NOT PSS. It is what
#            Activity Monitor shows as "Memory": includes compressed pages and
#            graphics memory charged to the process, excludes the shared-cache libraries.
#            The two numbers are not interchangeable: never compare them to the PSS rows.
#   window   tools/macprobe (CoreGraphics window list, polled every 5 ms)
#   paint    `screencapture` of the window; the PNG size jumps once the list renders
#   input    tools/macprobe synthetic mouse events (needs the Accessibility permission)
# Runs on macOS 13 or later, with the Xcode command line tools (swiftc). bash 3.2 safe.
#
# Environment (same names as the Linux script):
#   BENCH_RUNS=3  BENCH_IDLE_SECS=600  BENCH_THREADS=10  BENCH_SCROLL=4000
#   BENCH_CONVS=200  BENCH_MESSAGES=2000  BENCH_OUT=bench-results
#   BENCH_PAINT_BYTES=30000   PNG size that counts as "painted" (heuristic, see docs)
set -euo pipefail

SELF=$(realpath "$0")
cd "$(dirname "$SELF")/.."
RUNS=${BENCH_RUNS:-3}
IDLE_SECS=${BENCH_IDLE_SECS:-600}
THREADS=${BENCH_THREADS:-10}
SCROLL=${BENCH_SCROLL:-4000}
CONVS=${BENCH_CONVS:-200}
MESSAGES=${BENCH_MESSAGES:-2000}
OUT=${BENCH_OUT:-bench-results}
PAINT_BYTES=${BENCH_PAINT_BYTES:-30000}
BIN=bin/membench
PROBE=bin/macprobe

# Layout in points, relative to the window's top-left corner. The native menu bar is
# not inside the window, so the list starts higher than on Linux; the title bar is.
TITLEBAR=28         # window frame above the content
LIST_X=150
FIRST_ROW_Y=62      # centre of the first conversation row in the content (Linux: 90, menu strip)
ROW_STEP=78
VISIBLE_ROWS=6
LIST_WHEEL=120      # pixel-scroll events (28 px) on the list before each of the remaining threads
THREAD_X=650
THREAD_Y=300
SCROLL_DELTA=28     # px per event: about 0.28 messages, like one Linux wheel click
PANE_X=340          # the thread pane, for the first-click check
PANE_Y=60
PANE_W=600
PANE_H=500
PAINT_TIMEOUT_MS=20000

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

need() { command -v "$1" >/dev/null || { echo "bench-memory-macos: missing tool: $1" >&2; exit 2; }; }
now_ms() { perl -MTime::HiRes=time -e 'printf "%d\n", time*1000'; } # BSD date has no %N
file_bytes() { stat -f %z "$1" 2>/dev/null || echo 0; }

# to_kb "56.2M" -> 57548 (also K, G, or a bare number of bytes).
to_kb() {
  awk -v v="$1" 'BEGIN{ n=v+0; u=substr(v,length(v),1);
    if(u=="K")n=n; else if(u=="M")n=n*1024; else if(u=="G")n=n*1048576; else n=n/1024; printf "%d\n", n }'
}

# footprint_kb PID prints the current physical footprint in kB (empty if the process is gone).
footprint_kb() {
  local v
  v=$(vmmap -summary "$1" 2>/dev/null | awk '/^Physical footprint:/{print $3; exit}')
  [ -n "$v" ] && to_kb "$v"
}

# peak_footprint_kb PID prints the process's own peak physical footprint, in kB.
peak_footprint_kb() {
  local v
  v=$(vmmap -summary "$1" 2>/dev/null | awk '/^Physical footprint \(peak\):/{print $4; exit}')
  [ -n "$v" ] && to_kb "$v"
}

SAMPLE=0
sample() {
  SAMPLE=$(footprint_kb "$1") || SAMPLE=""
  if [ -z "$SAMPLE" ]; then echo "app died or footprint unreadable, see $OUT/run$RUN_NO.stderr" >&2; return 1; fi
}

# shot WID FILE saves a screenshot of the window; prints its size in bytes.
shot() { screencapture -x -o -l"$1" "$2" 2>/dev/null; file_bytes "$2"; }
# pane_shot X Y FILE saves the thread pane region (screen coordinates).
pane_shot() { screencapture -x -R"$1,$2,$PANE_W,$PANE_H" "$3" 2>/dev/null; file_bytes "$3"; }

inner() {
  RUN_NO=$1
  local run=$1 dir pid wid t0 t_map t_paint peak=0 info
  local wx wy i y before after
  dir=$(mktemp -d "${TMPDIR:-/tmp}/membench-XXXXXX"); chmod 700 "$dir"
  CUR_DIR=$dir
  "$BIN" seed -dir "$dir" -convs "$CONVS" -messages "$MESSAGES"
  sync
  t0=$(now_ms)
  "$BIN" run -dir "$dir" >/dev/null 2>"$OUT/run$run.stderr" &
  pid=$!; CUR_PID=$pid

  info=$("$PROBE" wait "$pid" "$PAINT_TIMEOUT_MS") || { echo "no window after ${PAINT_TIMEOUT_MS} ms, see $OUT/run$run.stderr" >&2; return 1; }
  # shellcheck disable=SC2086
  set -- $info; t_map=$(( $1 - t0 )); wid=$2; wx=$3; wy=$4
  while :; do # painted: the window PNG grows once the conversation list renders
    after=$(shot "$wid" "$OUT/run$run-1-painted.png")
    [ "$after" -ge "$PAINT_BYTES" ] && break
    [ $(( $(now_ms) - t0 )) -gt "$PAINT_TIMEOUT_MS" ] && { echo "window never painted ($after bytes)" >&2; return 1; }
    kill -0 "$pid" 2>/dev/null || { echo "app exited early, see $OUT/run$run.stderr" >&2; return 1; }
  done
  t_paint=$(( $(now_ms) - t0 ))

  sleep 5; sample "$pid"; local idle0=$SAMPLE

  local cx=$wx cy=$(( wy + TITLEBAR ))
  before=$(pane_shot $(( cx + PANE_X )) $(( cy + PANE_Y )) "$OUT/run$run-pane-before.png")
  for i in $(seq 0 $(( THREADS - 1 ))); do
    if [ "$i" -lt "$VISIBLE_ROWS" ]; then
      y=$(( cy + FIRST_ROW_Y + i * ROW_STEP ))
    else
      "$PROBE" scroll $(( cx + LIST_X )) $(( cy + FIRST_ROW_Y + 2 * ROW_STEP )) "$LIST_WHEEL" -"$SCROLL_DELTA"
      y=$(( cy + FIRST_ROW_Y + 2 * ROW_STEP ))
    fi
    "$PROBE" click $(( cx + LIST_X )) "$y"
    sleep 0.5
    if [ "$i" -eq 0 ]; then # the load phase is meaningless if a click does not open a thread
      sleep 1
      after=$(pane_shot $(( cx + PANE_X )) $(( cy + PANE_Y )) "$OUT/run$run-pane-after.png")
      if [ "$after" -le $(( before * 2 )) ]; then
        echo "the first click did not open a thread (pane PNG $before -> $after bytes): Accessibility permission? see $OUT/run$run-pane-*.png" >&2
        return 1
      fi
    fi
    sample "$pid"; [ "$SAMPLE" -gt "$peak" ] && peak=$SAMPLE
  done

  local dirn left
  for dirn in "$SCROLL_DELTA" "-$SCROLL_DELTA"; do # positive = wheel up = older messages first (CGEvent convention)
    left=$SCROLL
    while [ "$left" -gt 0 ]; do
      "$PROBE" scroll $(( cx + THREAD_X )) $(( cy + THREAD_Y )) 100 "$dirn"; left=$(( left - 100 ))
      sample "$pid"; [ "$SAMPLE" -gt "$peak" ] && peak=$SAMPLE
    done
    [ "$dirn" -gt 0 ] && shot "$wid" "$OUT/run$run-3-scrolled-to-oldest.png" >/dev/null
  done
  shot "$wid" "$OUT/run$run-2-loaded.png" >/dev/null
  sleep 3; sample "$pid"; local load=$SAMPLE

  sleep "$IDLE_SECS"; sample "$pid"; local idle=$SAMPLE
  local own_peak; own_peak=$(peak_footprint_kb "$pid" || echo "$peak")
  local db_mb=$(( $(file_bytes "$dir/cache.db") / 1048576 ))
  # run, map_ms, paint_ms, idle0, load_peak(max of samples), load_settled, idle, own_peak, db_mb   (kB)
  printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' \
    "$run" "$t_map" "$t_paint" "$idle0" "$peak" "$load" "$idle" "${own_peak:-0}" "$db_mb"
  cleanup
}

median() { cut -f"$1" "$2" | sort -n | awk '{v[NR]=$1} END{print v[int((NR+1)/2)]}'; }

report() {
  local f=$1
  local load_kb idle_kb
  load_kb=$(median 6 "$f")
  idle_kb=$(median 7 "$f")
  echo "macOS $(sw_vers -productVersion) $(uname -m), runs: $(wc -l <"$f" | tr -d ' ')  idle wait: ${IDLE_SECS}s  (median)"
  printf 'cold start, window shown  : %6s ms\n' "$(median 2 "$f")"
  printf 'cold start, first painted : %6s ms   (manual gate <=1000; PNG-size heuristic)\n' "$(median 3 "$f")"
  printf 'footprint 5 s after paint : %6s MB\n' "$(( $(median 4 "$f") / 1024 ))"
  printf 'footprint peak (sampled)  : %6s MB   (diagnostic; not gate)\n' "$(( $(median 5 "$f") / 1024 ))"
  printf 'footprint settled, load   : %6s MB (%s kB; gate <=153600 kB)\n' "$(( load_kb / 1024 ))" "$load_kb"
  printf 'footprint after idle      : %6s MB (%s kB; gate <=143360 kB; 120 stretch)\n' "$(( idle_kb / 1024 ))" "$idle_kb"
  printf 'footprint peak (process)  : %6s MB   (vmmap "peak")\n' "$(( $(median 8 "$f") / 1024 ))"
  printf 'cache.db on disk          : %6s MB\n' "$(median 9 "$f")"
}

main() {
  need vmmap; need screencapture; need swiftc; need perl; need go
  mkdir -p "$OUT" bin
  go build -o "$BIN" ./tools/membench
  swiftc -O -o "$PROBE" tools/macprobe/main.swift
  local results="$OUT/results.tsv"; : >"$results"
  local r
  for r in $(seq 1 "$RUNS"); do
    echo "run $r/$RUNS ..." >&2
    inner "$r" >>"$results"
  done
  report "$results" | tee "$OUT/report.txt"
}

main "$@"
