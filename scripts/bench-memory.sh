#!/usr/bin/env bash
# Memory and cold-start benchmark (ticket #16, docs/benchmarks.md).
#
# Measures, on Linux, the real UI over a full encrypted cache
# (200 conversations x 2,000 messages, tools/membench):
#   cold   time from exec to the window being mapped / completed list paint (ms)
#   idle0  PSS shortly after the first paint
#   load   peak and settled PSS after opening 10 threads and scrolling
#   idle   PSS after BENCH_IDLE_SECS with no input
# Targets (ADR-001 section 0): load <= 150 MB, idle <= 140 MB, paint <= 1 s.
# 120 MB idle remains a stretch goal, not a release gate.
#
# Environment:
#   BENCH_RUNS=3          runs; the report shows the median
#   BENCH_IDLE_SECS=600   idle wait before the last sample
#   BENCH_DISPLAY=current real logged-in desktop display and hardware GL
#   BENCH_THREADS=10      threads opened
#   BENCH_SCROLL=4000     maximum wheel controls per direction; never the workload score
#   BENCH_OUT=bench-results   result directory (gitignored)
#   BENCH_CONVS=200 BENCH_MESSAGES=2000   exact synthetic seed dimensions
#   BENCH_ARTIFACT_ONLY=1  use BENCH_BIN without running go build
#   BENCH_DRIVER=mouse|programmatic  explicit input driver; no fallback
#   BENCH_BIN=/absolute/path/to/membench  prebuilt binary; required in artifact mode
#   BENCH_CANDIDATE_SHA=<full main SHA>  clean candidate checkout and binary revision
#   BENCH_BIN_SHA256=<64 lowercase hex>  digest recorded by the trusted artifact build
#   --verify-artifact  validate the artifact without starting a benchmark
#
# Needs: xdotool, ImageMagick (import), glxinfo, hardware DRI.
# Linux only: macOS uses scripts/bench-memory-macos.md (manual, footprint).
set -euo pipefail

SELF=$(realpath "$0")
cd "$(dirname "$SELF")/.."
RUNS=${BENCH_RUNS:-3}
IDLE_SECS=${BENCH_IDLE_SECS:-600}
MODE=${BENCH_DISPLAY:-current}
THREADS=${BENCH_THREADS:-10}
SCROLL=${BENCH_SCROLL:-4000} # maximum wheel controls per direction; viewport proof decides success
OUT=${BENCH_OUT:-bench-results}
CONVS=${BENCH_CONVS:-200}
MESSAGES=${BENCH_MESSAGES:-2000}
BIN=${BENCH_BIN:-bin/membench}
ARTIFACT_ONLY=${BENCH_ARTIFACT_ONLY:-0}
DRIVER_KIND=${BENCH_DRIVER:-}
CLICK_DIAGNOSTIC=${BENCH_CLICK_DIAGNOSTIC:-0} # private synthetic first-click metadata only
[ "$CLICK_DIAGNOSTIC" = 0 ] || [ "$CLICK_DIAGNOSTIC" = 1 ] || { echo 'bench-memory: BENCH_CLICK_DIAGNOSTIC must be 0 or 1' >&2; exit 2; }
if [ "$CLICK_DIAGNOSTIC" = 1 ]; then
  source "$(dirname "$SELF")/bench-memory-click-debug.sh"
fi

# Layout of the 960x640 window (internal/config WindowWidth/Height) in pixels.
LIST_X=150          # inside the conversation list
FIRST_ROW_Y=90      # centre of the first conversation row
ROW_STEP=78         # distance between conversation rows (measured on the 960x640 window)
VISIBLE_ROWS=6      # rows fully visible at the start; the rest are reached by wheel-scrolling the list
LIST_WHEEL=4        # wheel clicks on the list before each of the remaining threads
THREAD_X=650        # inside the open thread
THREAD_Y=300
PAINT_COLOURS=100   # a rendered window has many more unique colours than a blank one
PANE_GEOMETRY=600x500+340+60 # the thread pane: nearly one colour when empty
PANE_COLOURS=500    # empty pane measures about 210 (anti-aliased label), an open thread about 950
PAINT_TIMEOUT_MS=20000

CUR_PID=""
CUR_DIR=""
ARTIFACT_DIR=""
cleanup() {
  [ -n "$CUR_PID" ] && kill "$CUR_PID" 2>/dev/null
  [ -n "$CUR_DIR" ] && rm -rf "$CUR_DIR"
  CUR_PID=""; CUR_DIR=""
}
cleanup_artifact() {
  [ -n "$ARTIFACT_DIR" ] && rm -rf -- "$ARTIFACT_DIR"
  ARTIFACT_DIR=""
}
cleanup_all() { cleanup; cleanup_artifact; }
trap cleanup_all EXIT
trap 'exit 130' INT TERM

need() { command -v "$1" >/dev/null || { echo "bench-memory: missing tool: $1" >&2; exit 2; }; }

artifact_fail() { echo "bench-memory: artifact validation failed: $1" >&2; exit 2; }

# verify_artifact reads a prebuilt binary and its Go VCS build metadata. It
# never builds source or runs the binary. The SHA-256 must come from the trusted
# artifact build record, not be calculated from a stale local binary here.
verify_artifact() {
  local candidate=${BENCH_CANDIDATE_SHA:-} expected=${BENCH_BIN_SHA256:-}
  [ -n "${BENCH_BIN:-}" ] && [ -n "$candidate" ] && [ -n "$expected" ] || artifact_fail 'BENCH_BIN, BENCH_CANDIDATE_SHA and BENCH_BIN_SHA256 are required'
  [[ $candidate =~ ^[0-9a-f]{40}$ ]] || artifact_fail 'candidate SHA must be a full lowercase commit SHA'
  [[ $expected =~ ^[0-9a-f]{64}$ ]] || artifact_fail 'binary SHA-256 must be 64 lowercase hex characters'
  [[ $BIN = /* ]] && [ -f "$BIN" ] && [ -x "$BIN" ] && [ ! -L "$BIN" ] || artifact_fail 'BENCH_BIN must be an executable, non-symlink absolute file'
  need git; need sha256sum; need go
  local head main_sha status digest metadata revision modified
  head=$(git rev-parse --verify HEAD 2>/dev/null) || artifact_fail 'cannot read candidate HEAD'
  main_sha=$(git rev-parse --verify refs/heads/main 2>/dev/null) || artifact_fail 'cannot read candidate main'
  [ "$head" = "$candidate" ] && [ "$main_sha" = "$candidate" ] || artifact_fail 'candidate SHA does not match main checkout'
  status=$(git status --porcelain --untracked-files=all 2>/dev/null) || artifact_fail 'cannot inspect candidate checkout'
  [ -z "$status" ] || artifact_fail 'candidate checkout is not clean'
  ARTIFACT_DIR=$(mktemp -d "${TMPDIR:-/tmp}/membench-artifact-XXXXXX" 2>/dev/null) || artifact_fail 'cannot create private artifact directory'
  chmod 700 "$ARTIFACT_DIR" 2>/dev/null || artifact_fail 'cannot secure private artifact directory'
  cp -- "$BIN" "$ARTIFACT_DIR/membench" 2>/dev/null || artifact_fail 'cannot copy BENCH_BIN privately'
  BIN="$ARTIFACT_DIR/membench"
  chmod 700 "$BIN" 2>/dev/null || artifact_fail 'cannot secure private artifact copy'
  [ -f "$BIN" ] && [ -x "$BIN" ] && [ ! -L "$BIN" ] || artifact_fail 'private artifact copy is not a regular executable'
  digest=$(sha256sum -- "$BIN") || artifact_fail 'cannot hash BENCH_BIN'
  [ "${digest%% *}" = "$expected" ] || artifact_fail 'binary SHA-256 mismatch'
  metadata=$(go version -m "$BIN" 2>/dev/null) || artifact_fail 'cannot read binary Go build metadata'
  revision=$(awk '$1=="build" && $2 ~ /^vcs.revision=/ {sub(/^vcs.revision=/,"",$2); print $2}' <<<"$metadata")
  modified=$(awk '$1=="build" && $2 ~ /^vcs.modified=/ {sub(/^vcs.modified=/,"",$2); print $2}' <<<"$metadata")
  [ "$revision" = "$candidate" ] && [ "$modified" = false ] || artifact_fail 'binary VCS revision is missing, modified or mismatched'
  echo "bench-memory: artifact verified for $candidate"
}

now_ms() { echo $(( $(date +%s%N) / 1000000 )); }

# pss_kb PID prints "PssKB RssKB PssAnonKB PssFileKB PssShmemKB" (empty if the process is gone).
pss_kb() {
  awk '/^Pss:/{p=$2} /^Rss:/{r=$2} /^Pss_Anon:/{a=$2} /^Pss_File:/{f=$2} /^Pss_Shmem:/{m=$2} END{print p, r, a, f, m}' "/proc/$1/smaps_rollup" 2>/dev/null
}

# sample PID NAME reads PSS into the global SAMPLE_* and fails if the app died.
sample() {
  local out
  out=$(pss_kb "$1") || out=""
  case $out in ''|' '*) echo "app died during the run, see $OUT/run$RUN_NO.stderr" >&2; return 1;; esac
  read -r SAMPLE_PSS SAMPLE_RSS SAMPLE_ANON SAMPLE_FILE SAMPLE_SHMEM <<<"$out"
}

# inner runs ONE benchmark run on the current $DISPLAY and prints one TSV line.
inner() {
  RUN_NO=$1
  local run=$1 dir pid wid t0 t_map t_paint peak=0 cur proof_file control_file dri_node
  proof_file="$OUT/run$run-proof.txt"
  control_file="$OUT/run$run-control.txt"
  proof_start_files "$proof_file" "$control_file" || {
    echo 'benchmark proof/control path already exists or is unsafe' >&2; return 1;
  }
  export MEMBENCH_PROOF_FILE="$(realpath "$proof_file")"
  export MEMBENCH_PROOF_CONTROL="$(realpath "$control_file")"
  unset MEMBENCH_CLICK_DEBUG
  CLICK_DEBUG_FILE=''
  if [ "$DRIVER_KIND" = mouse ] && [ "$CLICK_DIAGNOSTIC" = 1 ]; then
    need identify
    click_debug_start "$OUT/run$run-click-debug.txt"
    export MEMBENCH_CLICK_DEBUG="$CLICK_DEBUG_FILE"
  fi
  dir=$(mktemp -d "${TMPDIR:-/tmp}/membench-XXXXXX"); chmod 700 "$dir"
  CUR_DIR=$dir
  "$BIN" seed -dir "$dir" -convs "$CONVS" -messages "$MESSAGES" ${BENCH_PHOTOS:+-photos}
  [ "$(sed -n '2p' "$dir/.membench")" = 'conversations=200' ] &&
    [ "$(sed -n '3p' "$dir/.membench")" = 'messages_per_conversation=2000' ] || {
      echo 'synthetic seed dimensions do not match the accepted workload' >&2; return 1;
    }
  sync
  export LIBGL_ALWAYS_SOFTWARE=${LIBGL_ALWAYS_SOFTWARE:-}
  t0=$(now_ms)
  "$BIN" run -dir "$dir" -driver "$DRIVER_KIND" >/dev/null 2>"$OUT/run$run.stderr" &
  pid=$!; CUR_PID=$pid

  wid=""
  while [ -z "$wid" ]; do
    wid=$(xdotool search --onlyvisible --pid "$pid" --name '^Messages$' 2>/dev/null | head -1 || true)
    [ $(( $(now_ms) - t0 )) -gt $PAINT_TIMEOUT_MS ] && { echo "no window after ${PAINT_TIMEOUT_MS} ms" >&2; return 1; }
    kill -0 "$pid" 2>/dev/null || { echo "app exited early, see $OUT/run$run.stderr" >&2; return 1; }
    sleep 0.02
  done
  t_map=$(( $(now_ms) - t0 ))
  while :; do
    cur=$(import -window "$wid" -format %k info: 2>/dev/null || echo 0)
    [ "${cur:-0}" -ge $PAINT_COLOURS ] && break
    [ $(( $(now_ms) - t0 )) -gt $PAINT_TIMEOUT_MS ] && { echo "window never painted" >&2; return 1; }
    sleep 0.05
  done
  proof_wait "$proof_file" list_frame 1 || { echo 'synthetic list frame was not proved' >&2; return 1; }
  t_paint=$(( $(now_ms) - t0 ))
  dri_node=$(proof_process_dri_fd "$pid") || { echo 'measured process has no DRI render fd after first paint' >&2; return 1; }
  import -window "$wid" "$OUT/run$run-1-painted.png"

  sleep 5; sample "$pid"; idle0=$SAMPLE_PSS

  if [ "$DRIVER_KIND" = mouse ]; then
  local X=0 Y=0 k v
  while IFS="=" read -r k v; do # X= and Y= lines of xdotool's own output, digits only
    case $k in X|Y) [[ $v =~ ^[0-9]+$ ]] && printf -v "$k" %s "$v";; esac
  done < <(xdotool getwindowgeometry --shell "$wid")
  if [ -n "$CLICK_DEBUG_FILE" ]; then
    click_debug_snapshot before "$wid"
    click_debug_map "$OUT/run$run-1-painted.png" "$((X + LIST_X))" "$((Y + FIRST_ROW_Y))" "$LIST_X" "$FIRST_ROW_Y"
  fi
  local i y phase
  for i in $(seq 0 $((THREADS - 1))); do
    proof_command "$control_file" "open=$i"
    if [ "$i" -lt "$VISIBLE_ROWS" ]; then
      y=$((Y + FIRST_ROW_Y + i * ROW_STEP))
    else # scroll the list, then open the row under the same pixel (a new thread each time)
      if [ -n "$CLICK_DEBUG_FILE" ]; then
        if ! click_debug_guard_input list_wheel "$wid" "$((X + LIST_X))" "$((Y + FIRST_ROW_Y + 2 * ROW_STEP))" 5 "$LIST_WHEEL" 20; then
          import -window "$wid" "$OUT/run$run-input-failed.png"
          echo "list wheel pointer did not reach the synthetic window: see $CLICK_DEBUG_FILE" >&2
          return 1
        fi
      else
        xdotool mousemove $((X + LIST_X)) $((Y + FIRST_ROW_Y + 2 * ROW_STEP)) click --repeat "$LIST_WHEEL" --delay 20 5
      fi
      y=$((Y + FIRST_ROW_Y + 2 * ROW_STEP))
    fi
    if [ -n "$CLICK_DEBUG_FILE" ]; then
      phase=list_row
      [ "$i" -eq 0 ] && phase=first_row
      if ! click_debug_guard_input "$phase" "$wid" "$((X + LIST_X))" "$y" 1 1 0; then
        click_debug_snapshot after "$wid"
        import -window "$wid" "$OUT/run$run-input-failed.png"
        echo "row click pointer did not reach the synthetic window: see $CLICK_DEBUG_FILE" >&2
        return 1
      fi
    else
      xdotool mousemove $((X + LIST_X)) "$y" click 1
    fi
    sleep 0.4
    proof_wait "$proof_file" open_count "$((i + 1))" || {
      echo "synthetic thread $i did not render in the viewport" >&2; return 1;
    }
    if [ "$i" -eq 0 ] && [ -n "$CLICK_DEBUG_FILE" ]; then
      click_debug_snapshot after "$wid"
    fi
    if [ "$i" -eq 0 ]; then # the load phase is meaningless if a click does not open a thread
      sleep 1
      cur=$(import -window "$wid" -crop "${PANE_GEOMETRY}" -format %k info: 2>/dev/null || echo 0)
      if [ "${cur:-0}" -lt "$PANE_COLOURS" ]; then
        import -window "$wid" "$OUT/run$run-click-failed.png"
        echo "the first click did not open a thread (right pane has $cur colours): see $OUT/run$run-click-failed.png" >&2
        return 1
      fi
    fi
    sample "$pid"; [ "$SAMPLE_PSS" -gt "$peak" ] && peak=$SAMPLE_PSS
  done
  local dirn direction ready_key count_key left burst before pulse=0
  for dirn in 4 5; do # 4 = older, 5 = newer
    if [ "$dirn" = 4 ]; then
      direction=older; ready_key=older_ready; count_key=older_unique
    else
      direction=newer; ready_key=newer_ready; count_key=newer_unique
    fi
    proof_command "$control_file" "$direction"
    proof_wait "$proof_file" phase "$direction" || { echo "synthetic $direction phase did not begin" >&2; return 1; }
    sleep 0.1 # let the first completed frame establish the phase baseline
    left=$SCROLL
    while [ "$(proof_value "$proof_file" "$ready_key")" != 1 ]; do
      [ "$left" -gt 0 ] || { echo "$direction viewport traversal incomplete after $SCROLL wheel controls" >&2; return 1; }
      burst=10; [ "$left" -lt "$burst" ] && burst=$left
      before=$(proof_value "$proof_file" "$count_key")
      if ! click_debug_guard_input thread_wheel "$wid" "$((X + THREAD_X))" "$((Y + THREAD_Y))" "$dirn" "$burst" 15; then
        echo "thread wheel pointer did not reach the synthetic window: see $CLICK_DEBUG_FILE" >&2
        return 1
      fi
      pulse=$((pulse + 1))
      proof_command "$control_file" "pulse=$pulse"
      proof_wait_progress "$proof_file" "$count_key" "$before" || {
        echo "$direction wheel burst produced no observed viewport progress" >&2; return 1;
      }
      left=$((left - burst))
      sample "$pid"; [ "$SAMPLE_PSS" -gt "$peak" ] && peak=$SAMPLE_PSS
    done
    [ "$dirn" = 4 ] && import -window "$wid" "$OUT/run$run-3-scrolled-to-oldest.png"
  done
  proof_command "$control_file" finish
  proof_wait "$proof_file" proof_status passed || { echo 'synthetic viewport proof did not complete' >&2; return 1; }
  else
    local end_ms oldest_saved=0 phase status
    end_ms=$(( $(now_ms) + 600000 ))
    proof_command "$control_file" start
    while :; do
      status=$(proof_value "$proof_file" proof_status)
      [ "$status" != failed ] || { echo 'programmatic viewport proof failed' >&2; return 1; }
      [ "$status" != passed ] || break
      [ "$(now_ms)" -lt "$end_ms" ] || { echo 'programmatic viewport proof timed out' >&2; return 1; }
      kill -0 "$pid" 2>/dev/null || { echo "programmatic app exited: see $OUT/run$run.stderr" >&2; return 1; }
      phase=$(proof_value "$proof_file" phase)
      if [ "$phase" = newer ] && [ "$oldest_saved" = 0 ]; then
        import -window "$wid" "$OUT/run$run-3-scrolled-to-oldest.png"
        oldest_saved=1
      fi
      sample "$pid"; [ "$SAMPLE_PSS" -gt "$peak" ] && peak=$SAMPLE_PSS
      sleep 0.2
    done
  fi
  proof_require_complete "$proof_file" || { echo 'synthetic viewport proof is incomplete' >&2; return 1; }
  [ "$(proof_process_dri_fd "$pid")" = "$dri_node" ] || { echo 'measured process lost its DRI render fd during load' >&2; return 1; }
  import -window "$wid" "$OUT/run$run-2-loaded.png"
  sleep 3; sample "$pid"; load=$SAMPLE_PSS
  local load_ms idle_start_ms idle_sample_ms idle_wait_ms
  load_ms=$(( $(now_ms) - t0 ))

  idle_start_ms=$(now_ms)
  sleep "$IDLE_SECS"; sample "$pid"
  idle_sample_ms=$(( $(now_ms) - t0 ))
  idle_wait_ms=$(( $(now_ms) - idle_start_ms ))
  [ "$idle_wait_ms" -ge 600000 ] || { echo 'idle sample was taken before 600 seconds' >&2; return 1; }
  idle=$SAMPLE_PSS; idle_rss=$SAMPLE_RSS; idle_anon=$SAMPLE_ANON; idle_file=$SAMPLE_FILE; idle_shmem=$SAMPLE_SHMEM
  [ "$idle" -gt "$peak" ] && peak=$idle
  local db_mb; db_mb=$(( $(stat -c %s "$dir/cache.db" 2>/dev/null || echo 0) / 1048576 ))
  {
    printf 'run=%d\ncandidate_sha=%s\nbinary_sha256=%s\n' "$run" "$BENCH_CANDIDATE_SHA" "$BENCH_BIN_SHA256"
    printf 'display_mode=current\nsession_type=%s\nrenderer=%s\ndriver=%s\nfeature_flags=standard\n' "$SESSION_TYPE" "$RENDERER" "$DRIVER"
    printf 'process_dri_node=%s\npaint_dri_fd=1\nload_dri_fd=1\n' "$dri_node"
    printf 'os=%s\nkernel=%s\n' "$(uname -s)" "$(uname -r)"
    printf 'paint_ms=%d\nload_sample_ms=%d\nidle_sample_ms=%d\nidle_wait_ms=%d\n' \
      "$t_paint" "$load_ms" "$idle_sample_ms" "$idle_wait_ms"
    printf 'load_settled_kb=%d\nidle_pss_kb=%d\npeak_pss_kb=%d\n' "$load" "$idle" "$peak"
  } >>"$proof_file"
  # run, map_ms, paint_ms, idle0, load_peak, load_settled, idle, idle_rss, idle_anon, idle_file, db_mb, idle_shmem  (PSS in kB)
  printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' \
    "$run" "$t_map" "$t_paint" "$idle0" "$peak" "$load" "$idle" "$idle_rss" "$idle_anon" "$idle_file" "$db_mb" "${idle_shmem:-0}"
  cleanup
}

# median COLUMN FILE prints the middle of three validated raw TSV values.
median() { bench_raw_median "$1" "$2"; }

report() {
  local f=$1
  local paint load idle verdict
  bench_proof_score "$f" "$OUT" || return 1
  paint=$(median 3 "$f"); load=$(median 6 "$f"); idle=$(median 7 "$f")
  verdict=$(bench_absolute_verdict "$f")
  echo "runs: $(wc -l <"$f")  display: $MODE  idle wait: ${IDLE_SECS}s  (median)"
  printf 'cold start, window mapped : %6s ms   (diagnostic)\n' "$(median 2 "$f")"
  printf 'cold start, first painted : %6s ms\n' "$(median 3 "$f")"
  printf 'PSS 5 s after first paint : %6s MB\n' "$(( $(median 4 "$f") / 1024 ))"
  printf 'PSS peak during load      : %6s MB   (diagnostic)\n' "$(( $(median 5 "$f") / 1024 ))"
  printf 'PSS settled after load    : %6s MB   (target 150)\n' "$(( $(median 6 "$f") / 1024 ))"
  printf 'PSS after idle            : %6s MB   (target 140)\n' "$(( $(median 7 "$f") / 1024 ))"
  printf '  of which anonymous      : %6s MB   (Pss_Anon: Go heap, stacks, driver buffers)\n' "$(( $(median 9 "$f") / 1024 ))"
  printf '  of which file-backed    : %6s MB   (Pss_File: binary, shared libs, cache.db when on a disk filesystem)\n' "$(( $(median 10 "$f") / 1024 ))"
  printf '  of which shared memory  : %6s MB   (Pss_Shmem: tmpfs/shmem maps, incl. binary and cache.db when under a tmpfs such as /tmp)\n' "$(( $(median 12 "$f") / 1024 ))"
  printf 'cache.db on disk          : %6s MB\n' "$(median 11 "$f")"
  printf 'raw median: paint=%s ms load=%s kB idle=%s kB\n' "$paint" "$load" "$idle"
  printf 'absolute gates: %s  comparator: unavailable (new %s baseline)\n' "$verdict" "$METHOD_VERSION"
}

main() {
  if [ "${1:-}" = --verify-artifact ]; then
    [ "$#" -eq 1 ] && [ "$ARTIFACT_ONLY" = 1 ] || artifact_fail '--verify-artifact requires BENCH_ARTIFACT_ONLY=1'
    verify_artifact
    return
  fi
  [ "$#" -eq 0 ] || { echo 'bench-memory: unexpected argument' >&2; exit 2; }
  [ "$ARTIFACT_ONLY" = 0 ] || [ "$ARTIFACT_ONLY" = 1 ] || artifact_fail 'BENCH_ARTIFACT_ONLY must be 0 or 1'
  case $DRIVER_KIND in
    mouse) METHOD_VERSION=mouse-viewport-v2 ;;
    programmatic) METHOD_VERSION=programmatic-viewport-v1 ;;
    *) artifact_fail 'BENCH_DRIVER must explicitly be mouse or programmatic' ;;
  esac
  [ "$ARTIFACT_ONLY" = 1 ] && [ "$MODE" = current ] && [ "$RUNS" = 3 ] &&
    [ "$IDLE_SECS" = 600 ] && [ "$THREADS" = 10 ] &&
    [ "$CONVS" = 200 ] && [ "$MESSAGES" = 2000 ] &&
    { [ "$DRIVER_KIND" = programmatic ] || { [[ $SCROLL =~ ^[0-9]+$ ]] && (( SCROLL >= 1000 )); }; } ||
      artifact_fail 'accepted workload requires artifact-only, current display, 3 runs, 600s idle, 10 threads and a 200x2000 seed'
  [ "$DRIVER_KIND" != programmatic ] || [ -z "${BENCH_SCROLL+x}" ] || artifact_fail 'programmatic driver cannot use BENCH_SCROLL'
  [ "$DRIVER_KIND" != programmatic ] || [ "$CLICK_DIAGNOSTIC" = 0 ] || artifact_fail 'programmatic driver cannot use click input diagnostics'
  [ -z "${BENCH_PHOTOS:-}" ] && [ -z "${BENCH_LDFLAGS:-}" ] || artifact_fail 'accepted workload requires standard feature flags'
  [ "${LIBGL_ALWAYS_SOFTWARE:-0}" != 1 ] || artifact_fail 'software GL was forced'
  if [ "$ARTIFACT_ONLY" = 1 ]; then verify_artifact; fi
  source "$(dirname "$SELF")/bench-memory-proof.sh"
  source "$(dirname "$SELF")/bench-memory-score.sh"
  need xdotool; need import
  need glxinfo
  compgen -G '/dev/dri/renderD*' >/dev/null || artifact_fail 'hardware DRI render node is unavailable'
  SESSION_TYPE=${XDG_SESSION_TYPE:-unknown}
  case $SESSION_TYPE in x11|wayland) ;; *) artifact_fail 'unknown display session type' ;; esac
  local renderer_output
  renderer_output=$(glxinfo -B 2>/dev/null) || artifact_fail 'cannot inspect GL renderer'
  printf '%s\n' "$renderer_output" | grep -qi '^direct rendering: Yes' || artifact_fail 'GL direct rendering is unavailable'
  RENDERER=$(printf '%s\n' "$renderer_output" | sed -n 's/^[[:space:]]*OpenGL renderer string: //p' | head -1)
  bench_hardware_renderer "$RENDERER" || artifact_fail 'software or invalid GL renderer'
  DRIVER=$(printf '%s\n' "$renderer_output" | sed -n 's/^[[:space:]]*OpenGL version string: //p' | head -1)
  [ -n "$DRIVER" ] && [[ $DRIVER =~ ^[A-Za-z0-9.,_\(\)\ -]+$ ]] || artifact_fail 'invalid GL driver version'
  umask 077
  local repo_root resolved_out
  repo_root=$(git rev-parse --show-toplevel)
  resolved_out=$(realpath -m -- "$OUT")
  case $resolved_out in "$repo_root"/*) ;; *) artifact_fail 'BENCH_OUT must be inside the repository' ;; esac
  [ ! -L "$OUT" ] || artifact_fail 'BENCH_OUT cannot be a symlink'
  mkdir -p "$OUT"
  chmod 0700 "$OUT"
  git check-ignore -q -- "$OUT" || artifact_fail 'BENCH_OUT must be gitignored'
  OUT=$(realpath "$OUT")
  if [ "$DRIVER_KIND" = mouse ] && [ "$CLICK_DIAGNOSTIC" = 0 ]; then
    CLICK_DIAGNOSTIC=1
    source "$(dirname "$SELF")/bench-memory-click-debug.sh"
  fi
  local results="$OUT/results.tsv"
  proof_start_results "$results" || artifact_fail 'BENCH_OUT already contains artifacts; use a fresh attempt directory'
  local r
  for r in $(seq 1 "$RUNS"); do
    echo "run $r/$RUNS ..." >&2
    inner "$r" >>"$results"
  done
  report "$results" | tee "$OUT/report.txt"
}

main "$@"
