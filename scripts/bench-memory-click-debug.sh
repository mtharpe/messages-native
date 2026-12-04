#!/usr/bin/env bash
# Private, parsed click geometry for the synthetic membench run only (#25).
# Sourced by bench-memory.sh when BENCH_CLICK_DIAGNOSTIC=1.

CLICK_DEBUG_ROW_POLL_STEPS=20
CLICK_DEBUG_ROW_POLL_DELAY=0.05 # at most one second after the existing paint wait
CLICK_DEBUG_POINTER_POLL_STEPS=10
CLICK_DEBUG_POINTER_POLL_DELAY=0.02 # at most 200 ms for X11 motion delivery
CLICK_DEBUG_POINTER_TOLERANCE=1

click_debug_start() {
  local path=$1 repo_root resolved_dir
  git check-ignore -q -- "$path" || { echo 'bench-memory: click debug path must be gitignored' >&2; return 2; }
  [ ! -e "$path" ] && [ ! -L "$path" ] || { echo 'bench-memory: click debug file already exists' >&2; return 2; }
  repo_root=$(git rev-parse --show-toplevel) || return 2
  resolved_dir=$(realpath -- "$(dirname "$path")") || return 2
  case $resolved_dir in
    "$repo_root"/*) ;;
    *) echo 'bench-memory: click debug directory must stay inside the repository' >&2; return 2 ;;
  esac
  chmod 0700 "$resolved_dir"
  (umask 077; : >"$path")
  chmod 0600 "$path"
  CLICK_DEBUG_FILE=$(realpath "$path")
}

click_debug_value() {
  awk -F= -v key="$1" '$1 == key { value=$2 } END { print value }' "$CLICK_DEBUG_FILE"
}

click_debug_wait_row_bounds() {
  local step status
  for ((step=0; step<CLICK_DEBUG_ROW_POLL_STEPS; step++)); do
    status=$(click_debug_value ui_bounds_status)
    case $status in ready|unavailable) return 0 ;; esac
    sleep "$CLICK_DEBUG_ROW_POLL_DELAY"
  done
  return 0 # map records missing rather than inventing row bounds
}

# In diagnostic mode, keep the original root target and verify pointer
# delivery before every xdotool click invocation (rows and wheel bursts).
click_debug_guard_input() {
  local phase=$1 wid=$2 target_x=$3 target_y=$4 button=$5 repeat=$6 delay=$7
  local step key value pointer_x='' pointer_y='' pointer_window=''
  local client_x client_y row_x row_y row_w row_h
  case $phase in first_row|list_row|list_wheel|thread_wheel) ;; *) return 2 ;; esac
  [[ $wid =~ ^[0-9]+$ && $target_x =~ ^-?[0-9]+$ && $target_y =~ ^-?[0-9]+$ &&
     $button =~ ^[145]$ && $repeat =~ ^[0-9]+$ && $delay =~ ^[0-9]+$ ]] || return 2
  (( repeat > 0 )) || return 2
  printf 'input_phase=%s\n' "$phase" >>"$CLICK_DEBUG_FILE"
  if ! xdotool mousemove "$target_x" "$target_y"; then
    printf 'pointer_delivery_status=move_error\n' >>"$CLICK_DEBUG_FILE"
    return 1
  fi
  for ((step=0; step<CLICK_DEBUG_POINTER_POLL_STEPS; step++)); do
    pointer_x=''; pointer_y=''; pointer_window=''
    while IFS='=' read -r key value; do
      [[ $value =~ ^-?[0-9]+$ ]] || continue
      case $key in
        X) pointer_x=$value ;;
        Y) pointer_y=$value ;;
        WINDOW) pointer_window=$value ;;
      esac
    done < <(xdotool getmouselocation --shell 2>/dev/null || true)
    if [[ $pointer_x =~ ^-?[0-9]+$ && $pointer_y =~ ^-?[0-9]+$ && $pointer_window == "$wid" ]] &&
       (( pointer_x >= target_x - CLICK_DEBUG_POINTER_TOLERANCE && pointer_x <= target_x + CLICK_DEBUG_POINTER_TOLERANCE &&
          pointer_y >= target_y - CLICK_DEBUG_POINTER_TOLERANCE && pointer_y <= target_y + CLICK_DEBUG_POINTER_TOLERANCE )); then
      break
    fi
    sleep "$CLICK_DEBUG_POINTER_POLL_DELAY"
  done
  if [[ $pointer_x =~ ^-?[0-9]+$ ]]; then printf 'delivery_pointer_x=%s\n' "$pointer_x" >>"$CLICK_DEBUG_FILE"; fi
  if [[ $pointer_y =~ ^-?[0-9]+$ ]]; then printf 'delivery_pointer_y=%s\n' "$pointer_y" >>"$CLICK_DEBUG_FILE"; fi
  if [[ $pointer_window =~ ^[0-9]+$ ]]; then printf 'delivery_pointer_window=%s\n' "$pointer_window" >>"$CLICK_DEBUG_FILE"; fi
  if [[ $pointer_window != "$wid" || ! $pointer_x =~ ^-?[0-9]+$ || ! $pointer_y =~ ^-?[0-9]+$ ]] ||
     (( pointer_x < target_x - CLICK_DEBUG_POINTER_TOLERANCE || pointer_x > target_x + CLICK_DEBUG_POINTER_TOLERANCE ||
        pointer_y < target_y - CLICK_DEBUG_POINTER_TOLERANCE || pointer_y > target_y + CLICK_DEBUG_POINTER_TOLERANCE )); then
    printf 'pointer_delivery_status=stale\n' >>"$CLICK_DEBUG_FILE"
    return 1
  fi
  if [ "$phase" = first_row ]; then
    client_x=$(click_debug_value before_client_x)
    client_y=$(click_debug_value before_client_y)
    row_x=$(click_debug_value row_client_x); row_y=$(click_debug_value row_client_y)
    row_w=$(click_debug_value row_client_width); row_h=$(click_debug_value row_client_height)
    if [[ ! $client_x =~ ^-?[0-9]+$ || ! $client_y =~ ^-?[0-9]+$ ||
          ! $row_x =~ ^-?[0-9]+([.][0-9]+)?$ || ! $row_y =~ ^-?[0-9]+([.][0-9]+)?$ ||
          ! $row_w =~ ^[0-9]+([.][0-9]+)?$ || ! $row_h =~ ^[0-9]+([.][0-9]+)?$ ]] ||
       ! awk -v px="$pointer_x" -v py="$pointer_y" -v x="$client_x" -v y="$client_y" \
         -v rx="$row_x" -v ry="$row_y" -v rw="$row_w" -v rh="$row_h" 'BEGIN { exit !(px >= x+rx && px < x+rx+rw && py >= y+ry && py < y+ry+rh) }'; then
      printf 'pointer_delivery_status=outside_first_row\n' >>"$CLICK_DEBUG_FILE"
      return 1
    fi
  fi
  if [ "$repeat" -eq 1 ]; then
    xdotool click "$button" || { printf 'pointer_delivery_status=click_error\n' >>"$CLICK_DEBUG_FILE"; return 1; }
  elif ! xdotool click --repeat "$repeat" --delay "$delay" "$button"; then
    printf 'pointer_delivery_status=click_error\n' >>"$CLICK_DEBUG_FILE"
    return 1
  fi
  printf 'pointer_delivery_status=clicked\n' >>"$CLICK_DEBUG_FILE"
}

click_debug_guard_first_click() {
  click_debug_guard_input first_row "$1" "$2" "$3" 1 1 0
}

click_debug_snapshot() {
  local phase=$1 wid=$2 key value
  [[ $wid =~ ^[0-9]+$ ]] || return 2
  {
    printf '%s_window_id=%s\n' "$phase" "$wid"
    while IFS='=' read -r key value; do
      [[ $value =~ ^-?[0-9]+$ ]] || continue
      case $key in
        X) printf '%s_window_x=%s\n' "$phase" "$value" ;;
        Y) printf '%s_window_y=%s\n' "$phase" "$value" ;;
        WIDTH) printf '%s_window_width=%s\n' "$phase" "$value" ;;
        HEIGHT) printf '%s_window_height=%s\n' "$phase" "$value" ;;
      esac
    done < <(xdotool getwindowgeometry --shell "$wid" 2>/dev/null || true)
    while IFS='=' read -r key value; do
      [[ $value =~ ^-?[0-9]+$ ]] || continue
      case $key in
        X) printf '%s_pointer_x=%s\n' "$phase" "$value" ;;
        Y) printf '%s_pointer_y=%s\n' "$phase" "$value" ;;
        WINDOW) printf '%s_pointer_window=%s\n' "$phase" "$value" ;;
      esac
    done < <(xdotool getmouselocation --shell 2>/dev/null || true)
    for key in getwindowfocus getactivewindow; do
      value=$(xdotool "$key" 2>/dev/null || true)
      [[ $value =~ ^[0-9]+$ ]] || continue
      if [ "$key" = getwindowfocus ]; then
        printf '%s_focus_window=%s\n' "$phase" "$value"
      else
        printf '%s_active_window=%s\n' "$phase" "$value"
      fi
    done
    if command -v xwininfo >/dev/null; then
      xwininfo -id "$wid" 2>/dev/null | awk -v p="$phase" '
        /Absolute upper-left X:/ && $NF ~ /^-?[0-9]+$/ { print p "_client_x=" $NF }
        /Absolute upper-left Y:/ && $NF ~ /^-?[0-9]+$/ { print p "_client_y=" $NF }
      ' || true
    fi
    if command -v xprop >/dev/null; then
      xprop -id "$wid" _NET_FRAME_EXTENTS 2>/dev/null | awk -v p="$phase" -F= '
        NF == 2 {
          n=split($2, a, ","); if (n != 4) next
          for (i=1; i<=4; i++) { gsub(/[[:space:]]/, "", a[i]); if (a[i] !~ /^[0-9]+$/) exit }
          print p "_frame_left=" a[1] "\n" p "_frame_right=" a[2] "\n" p "_frame_top=" a[3] "\n" p "_frame_bottom=" a[4]
        }
      ' || true
    fi
    if command -v xdpyinfo >/dev/null; then
      xdpyinfo 2>/dev/null | awk -v p="$phase" '
        /dimensions:/ && $2 ~ /^[0-9]+x[0-9]+$/ { split($2, a, "x"); print p "_display_width=" a[1] "\n" p "_display_height=" a[2] }
        /resolution:/ && $2 ~ /^[0-9]+x[0-9]+$/ { split($2, a, "x"); print p "_dpi_x=" a[1] "\n" p "_dpi_y=" a[2] }
      ' || true
    fi
    for key in FYNE_SCALE GDK_SCALE GDK_DPI_SCALE; do
      value=${!key:-}
      if [[ $value =~ ^[0-9]+([.][0-9]+)?$ ]]; then
        printf '%s_%s=%s\n' "$phase" "${key,,}" "$value"
      fi
    done
  } >>"$CLICK_DEBUG_FILE"
}

# Maps the unchanged xdotool target, the screenshot and the Fyne first-row
# bounds. An unknown frame/screenshot offset stays explicitly unresolved.
click_debug_map() {
  local screenshot=$1 root_x=$2 root_y=$3 relative_x=$4 relative_y=$5
  local image_w image_h win_x win_y win_w win_h client_x client_y left right top bottom
  local origin_x='' origin_y='' mode=unresolved row_x row_y row_w row_h scale
  click_debug_wait_row_bounds
  read -r image_w image_h < <(identify -format '%w %h\n' "$screenshot" 2>/dev/null || true)
  [[ $image_w =~ ^[0-9]+$ && $image_h =~ ^[0-9]+$ ]] || return 2
  win_x=$(click_debug_value before_window_x); win_y=$(click_debug_value before_window_y)
  win_w=$(click_debug_value before_window_width); win_h=$(click_debug_value before_window_height)
  client_x=$(click_debug_value before_client_x); client_y=$(click_debug_value before_client_y)
  left=$(click_debug_value before_frame_left); right=$(click_debug_value before_frame_right)
  top=$(click_debug_value before_frame_top); bottom=$(click_debug_value before_frame_bottom)
  {
    printf 'screenshot_width=%s\nscreenshot_height=%s\n' "$image_w" "$image_h"
    printf 'click_root_x=%s\nclick_root_y=%s\nclick_client_relative_x=%s\nclick_client_relative_y=%s\n' "$root_x" "$root_y" "$relative_x" "$relative_y"
    printf 'click_script_window_x=%s\nclick_script_window_y=%s\n' "$((root_x - relative_x))" "$((root_y - relative_y))"
  } >>"$CLICK_DEBUG_FILE"
  if [[ $win_x =~ ^-?[0-9]+$ && $win_y =~ ^-?[0-9]+$ && $win_w =~ ^[0-9]+$ && $win_h =~ ^[0-9]+$ &&
        $client_x == "$win_x" && $client_y == "$win_y" ]] &&
     (( win_x == root_x - relative_x && win_y == root_y - relative_y )); then
    if (( image_w == win_w && image_h == win_h )); then
      origin_x=$win_x; origin_y=$win_y; mode=client_exact
    elif [[ $left =~ ^[0-9]+$ && $right =~ ^[0-9]+$ && $top =~ ^[0-9]+$ && $bottom =~ ^[0-9]+$ ]] &&
         (( image_w == win_w + left + right && image_h == win_h + top + bottom )); then
      origin_x=$((win_x - left)); origin_y=$((win_y - top)); mode=frame_extents
    fi
  fi
  printf 'screenshot_offset_status=%s\n' "$mode" >>"$CLICK_DEBUG_FILE"
  if [ "$mode" != unresolved ]; then
    printf 'screenshot_root_x=%s\nscreenshot_root_y=%s\nclick_screenshot_x=%s\nclick_screenshot_y=%s\n' \
      "$origin_x" "$origin_y" "$((root_x - origin_x))" "$((root_y - origin_y))" >>"$CLICK_DEBUG_FILE"
  fi
  row_x=$(click_debug_value ui_first_row_x); row_y=$(click_debug_value ui_first_row_y)
  row_w=$(click_debug_value ui_first_row_width); row_h=$(click_debug_value ui_first_row_height)
  scale=$(click_debug_value ui_scale)
  if [[ $row_x =~ ^-?[0-9]+([.][0-9]+)?$ && $row_y =~ ^-?[0-9]+([.][0-9]+)?$ &&
        $row_w =~ ^[0-9]+([.][0-9]+)?$ && $row_h =~ ^[0-9]+([.][0-9]+)?$ && $scale =~ ^[0-9]+([.][0-9]+)?$ ]] &&
     awk -v w="$row_w" -v h="$row_h" -v scale="$scale" 'BEGIN { exit !(w > 0 && h > 0 && scale > 0) }'; then
    printf 'row_bounds_status=fyne_benchmark\n' >>"$CLICK_DEBUG_FILE"
    awk -v x="$row_x" -v y="$row_y" -v w="$row_w" -v h="$row_h" -v scale="$scale" \
      -v ox="$origin_x" -v oy="$origin_y" -v cx="$win_x" -v cy="$win_y" -v mode="$mode" 'BEGIN {
        printf "row_client_x=%.2f\nrow_client_y=%.2f\nrow_client_width=%.2f\nrow_client_height=%.2f\n", x*scale, y*scale, w*scale, h*scale
        if (mode != "unresolved") {
          printf "row_screenshot_x=%.2f\nrow_screenshot_y=%.2f\nrow_screenshot_width=%.2f\nrow_screenshot_height=%.2f\n", cx+x*scale-ox, cy+y*scale-oy, w*scale, h*scale
        }
      }' >>"$CLICK_DEBUG_FILE"
  else
    printf 'row_bounds_status=missing\n' >>"$CLICK_DEBUG_FILE"
  fi
}
