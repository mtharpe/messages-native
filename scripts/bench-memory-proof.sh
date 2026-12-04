#!/usr/bin/env bash
# Synthetic-only UI proof controls for bench-memory.sh. The membench process
# confirms completed viewport frames; shell input and wheel counts are not proof.

PROOF_POLL_DELAY=0.05
PROOF_WAIT_STEPS=400 # up to 20 seconds for a thread/page render

# A candidate may be measured again only in a new attempt directory. Refuse
# every existing artifact before creating results.tsv; a rerun must preserve
# prior rows even if it would later fail on an existing proof/control path.
proof_start_results() {
  local path=$1 dir first tmp
  dir=$(dirname "$path")
  [ "$(basename "$path")" = results.tsv ] && [ -d "$dir" ] && [ ! -L "$dir" ] &&
    [ "$(stat -c %a "$dir")" = 700 ] || return 2
  first=$(find "$dir" -mindepth 1 -maxdepth 1 -print -quit) || return 2
  [ -z "$first" ] || return 2
  tmp=$(mktemp "$dir/.results-init.XXXXXX") || return 2
  if ! ln -- "$tmp" "$path"; then
    rm -f -- "$tmp"
    return 2
  fi
  rm -f -- "$tmp"
  [ -f "$path" ] && [ ! -L "$path" ] && [ "$(stat -c %a "$path")" = 600 ]
}

# Verify the measured process itself holds a character-device DRI render fd.
# The optional roots exist only for deterministic non-GPU fixtures.
proof_process_dri_fd() {
  local pid=$1 proc_root=${2:-/proc} dri_root=${3:-/dev/dri} fd target node
  [[ $pid =~ ^[0-9]+$ ]] || return 2
  for fd in "$proc_root/$pid/fd/"*; do
    target=$(readlink -- "$fd" 2>/dev/null) || continue
    case $target in
      "$dri_root"/renderD*)
        node=${target##*/}
        if [[ $node =~ ^renderD[0-9]+$ ]] && [ -c "$target" ]; then
          printf '%s\n' "$node"
          return 0
        fi
        ;;
    esac
  done
  return 1
}

# Create final names through exclusive hard links from private mktemp files.
# A preexisting regular file or symlink makes ln fail without opening it.
proof_start_files() {
  local proof=$1 control=$2 path tmp
  [ "$(dirname "$proof")" = "$(dirname "$control")" ] || return 2
  for path in "$proof" "$control"; do
    tmp=$(mktemp "$(dirname "$path")/.proof-init.XXXXXX") || return 2
    if ! ln -- "$tmp" "$path"; then
      rm -f -- "$tmp"
      return 2
    fi
    rm -f -- "$tmp"
    [ -f "$path" ] && [ ! -L "$path" ] && [ "$(stat -c %a "$path")" = 600 ] || return 2
  done
}

proof_value() {
  local path=$1 key=$2
  awk -F= -v key="$key" '$1 == key { value=$2 } END { print value }' "$path"
}

proof_command() {
  local path=$1 command=$2 tmp
  case $command in
    start|open=[0-9]|older|newer|finish) ;;
    pulse=*) [[ ${command#pulse=} =~ ^[1-9][0-9]*$ ]] || return 2 ;;
    *) return 2 ;;
  esac
  [ -f "$path" ] && [ ! -L "$path" ] || return 2
  tmp=$(mktemp "${path}.tmp.XXXXXX") || return 2
  if ! printf '%s\n' "$command" >"$tmp"; then rm -f -- "$tmp"; return 2; fi
  mv -- "$tmp" "$path"
}

proof_wait() {
  local path=$1 key=$2 expected=$3 step value status
  for ((step=0; step<PROOF_WAIT_STEPS; step++)); do
    status=$(proof_value "$path" proof_status)
    [ "$status" = failed ] && return 1
    value=$(proof_value "$path" "$key")
    [ "$value" = "$expected" ] && return 0
    sleep "$PROOF_POLL_DELAY"
  done
  return 1
}

proof_wait_progress() {
  local path=$1 key=$2 before=$3 step value status
  [[ $before =~ ^[0-9]+$ ]] || return 2
  for ((step=0; step<PROOF_WAIT_STEPS; step++)); do
    status=$(proof_value "$path" proof_status)
    [ "$status" = failed ] && return 1
    value=$(proof_value "$path" "$key")
    [[ $value =~ ^[0-9]+$ ]] && (( value > before )) && return 0
    sleep "$PROOF_POLL_DELAY"
  done
  return 1
}

proof_require_complete() {
  local path=$1
  [ "$(proof_value "$path" proof_status)" = passed ] &&
    [ "$(proof_value "$path" list_frame)" = 1 ] &&
    [ "$(proof_value "$path" open_count)" = 10 ] &&
    [ "$(proof_value "$path" older_ready)" = 1 ] &&
    [ "$(proof_value "$path" newer_ready)" = 1 ]
}
