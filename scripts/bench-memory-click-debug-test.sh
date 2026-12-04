#!/usr/bin/env bash
# Synthetic parser fixture: no app, X server, source build or benchmark run.
set -euo pipefail

SOURCE=$(realpath "$(dirname "$0")/bench-memory-click-debug.sh")
FIXTURE_DIR=$(mktemp -d)
trap 'rm -rf "$FIXTURE_DIR"' EXIT
mkdir -p "$FIXTURE_DIR/repo/bench-results/probe" "$FIXTURE_DIR/tools"
printf 'bench-results/\n' >"$FIXTURE_DIR/repo/.gitignore"
git -C "$FIXTURE_DIR/repo" init -q -b main
cat >"$FIXTURE_DIR/tools/xdotool" <<'STUB'
#!/bin/sh
case "$1" in
  getwindowgeometry) printf 'X=100\nY=200\nWIDTH=960\nHEIGHT=640\nSCREEN=0\nSECRET=not-for-log\n' ;;
  getmouselocation)
    if [ "${TEST_POINTER_STALE:-0}" = 1 ]; then
      printf 'X=1692\nY=1202\nSCREEN=0\nWINDOW=99\n'
    else
      printf 'X=250\nY=290\nSCREEN=0\nWINDOW=42\n'
    fi ;;
  mousemove) : ;;
  click) printf 'click\n' >>"$TEST_CLICK_TRACE" ;;
  getwindowfocus|getactivewindow) printf '42\n' ;;
esac
STUB
cat >"$FIXTURE_DIR/tools/xwininfo" <<'STUB'
#!/bin/sh
if [ "${TEST_CLIENT_OFFSET:-0}" = 1 ]; then
  printf 'Absolute upper-left X: 100\nAbsolute upper-left Y: 300\nPrivate title: do not log\n'
else
  printf 'Absolute upper-left X: 100\nAbsolute upper-left Y: 200\nPrivate title: do not log\n'
fi
STUB
cat >"$FIXTURE_DIR/tools/xprop" <<'STUB'
#!/bin/sh
printf '_NET_FRAME_EXTENTS(CARDINAL) = 25, 25, 62, 25\n'
STUB
cat >"$FIXTURE_DIR/tools/xdpyinfo" <<'STUB'
#!/bin/sh
printf '  dimensions:    1280x800 pixels\n  resolution:    96x96 dots per inch\n  Private display data: do not log\n'
STUB
cat >"$FIXTURE_DIR/tools/identify" <<'STUB'
#!/bin/sh
if [ "${SCREENSHOT_SHAPE:-}" = ambiguous ]; then printf '999 777\n'; else printf '1010 727\n'; fi
STUB
chmod 700 "$FIXTURE_DIR/tools/"*

cd "$FIXTURE_DIR/repo"
export PATH="$FIXTURE_DIR/tools:$PATH"
export TEST_CLICK_TRACE="$FIXTURE_DIR/clicks"
: >"$TEST_CLICK_TRACE"
source "$SOURCE"
debug=bench-results/probe/run1-click-debug.txt
click_debug_start "$debug"
[ "$(stat -c %a "$debug")" = 600 ] || { echo 'click debug is not private' >&2; exit 1; }
[ "$(stat -c %a "$(dirname "$debug")")" = 700 ] || { echo 'click debug directory is not private' >&2; exit 1; }
printf 'ui_bounds_status=ready\nui_first_row_x=4.00\nui_first_row_y=40.00\nui_first_row_width=320.00\nui_first_row_height=78.00\nui_scale=1.00\n' >>"$debug"
click_debug_snapshot before 42
click_debug_map "$FIXTURE_DIR/painted.png" 250 290 150 90
click_debug_snapshot after 42
for expected in \
  'before_window_x=100' 'before_client_x=100' 'before_frame_top=62' \
  'before_pointer_window=42' 'before_focus_window=42' 'before_active_window=42' \
  'before_display_width=1280' 'before_dpi_x=96' \
  'click_root_x=250' 'click_client_relative_y=90' 'click_script_window_x=100' 'click_screenshot_x=175' \
  'screenshot_offset_status=frame_extents' 'row_bounds_status=fyne_benchmark' \
  'row_screenshot_x=29.00' 'row_screenshot_y=102.00' 'after_focus_window=42'; do
  grep -Fxq "$expected" "$debug" || { echo "missing parsed field: $expected" >&2; exit 1; }
done
if grep -Eiq 'secret|private title|private display|messages|cookie' "$debug"; then
  echo 'click debug leaked a full command output' >&2; exit 1
fi

second=bench-results/probe/ambiguous/run1-click-debug.txt
mkdir -p "$(dirname "$second")"
click_debug_start "$second"
printf 'ui_bounds_status=ready\nui_first_row_x=4.00\nui_first_row_y=40.00\nui_first_row_width=320.00\nui_first_row_height=78.00\nui_scale=1.00\n' >>"$second"
click_debug_snapshot before 42
SCREENSHOT_SHAPE=ambiguous click_debug_map "$FIXTURE_DIR/painted.png" 250 290 150 90
grep -Fxq 'screenshot_offset_status=unresolved' "$second"
grep -Fxq 'row_bounds_status=fyne_benchmark' "$second"
if grep -q '^click_screenshot_x=' "$second"; then
  echo 'ambiguous screenshot mapping invented a click coordinate' >&2; exit 1
fi

delayed=bench-results/probe/delayed/run1-click-debug.txt
mkdir -p "$(dirname "$delayed")"
click_debug_start "$delayed"
click_debug_snapshot before 42
(
  sleep 0.1
  printf 'ui_bounds_status=ready\nui_first_row_x=4.00\nui_first_row_y=40.00\nui_first_row_width=320.00\nui_first_row_height=78.00\nui_scale=1.00\n' >>"$delayed"
) &
click_debug_map "$FIXTURE_DIR/painted.png" 250 290 150 90
wait
grep -Fxq 'row_bounds_status=fyne_benchmark' "$delayed"

CLICK_DEBUG_FILE=$(realpath "$debug")
click_debug_guard_first_click 42 250 290
[ "$(wc -l <"$TEST_CLICK_TRACE")" -eq 1 ] || { echo 'valid pointer did not click once' >&2; exit 1; }
click_debug_guard_input list_wheel 42 250 290 5 4 20
[ "$(wc -l <"$TEST_CLICK_TRACE")" -eq 2 ] || { echo 'valid list wheel burst did not click once' >&2; exit 1; }
if TEST_POINTER_STALE=1 click_debug_guard_first_click 42 250 290; then
  echo 'stale pointer was allowed to click' >&2; exit 1
fi
if TEST_POINTER_STALE=1 click_debug_guard_input list_row 42 250 290 1 1 0; then
  echo 'later row clicked with a stale pointer' >&2; exit 1
fi
if TEST_POINTER_STALE=1 click_debug_guard_input thread_wheel 42 250 290 4 100 2; then
  echo 'thread wheel clicked with a stale pointer' >&2; exit 1
fi
[ "$(wc -l <"$TEST_CLICK_TRACE")" -eq 2 ] || { echo 'stale pointer clicked another window' >&2; exit 1; }
grep -Fxq 'pointer_delivery_status=stale' "$debug"

offset=bench-results/probe/client-offset/run1-click-debug.txt
mkdir -p "$(dirname "$offset")"
click_debug_start "$offset"
printf 'ui_bounds_status=ready\nui_first_row_x=4.00\nui_first_row_y=40.00\nui_first_row_width=320.00\nui_first_row_height=78.00\nui_scale=1.00\n' >>"$offset"
TEST_CLIENT_OFFSET=1 click_debug_snapshot before 42
SCREENSHOT_SHAPE=ambiguous click_debug_map "$FIXTURE_DIR/painted.png" 250 290 150 90
if TEST_CLIENT_OFFSET=1 click_debug_guard_first_click 42 250 290; then
  echo 'wrong window origin allowed a click outside the real client row' >&2; exit 1
fi
[ "$(wc -l <"$TEST_CLICK_TRACE")" -eq 2 ] || { echo 'client-offset case clicked another area' >&2; exit 1; }
grep -Fxq 'pointer_delivery_status=outside_first_row' "$offset"

mkdir -p "$FIXTURE_DIR/outside"
ln -s "$FIXTURE_DIR/outside" bench-results/escape
if click_debug_start bench-results/escape/run1-click-debug.txt 2>/dev/null; then
  echo 'click debug followed a gitignored path outside the repository' >&2; exit 1
fi
[ ! -e "$FIXTURE_DIR/outside/run1-click-debug.txt" ] || {
  echo 'click debug wrote outside the repository' >&2; exit 1
}

echo 'bench-memory click debug parser: OK'
