#!/usr/bin/env bash
# Checks for the live C2 run (docs/live-test-runbook.md). Every check prints
# counts and yes/no answers only: never a secret, a QR, an address or a
# message text, so its output can go into the report as is.
set -euo pipefail

APP_ID="dev.messagesnative.app"
MIN_AVAILABLE_MEMORY_MIB=2560
KEYCHAIN_CHECKER="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)/bin/c2-keychain"
TRACE_DIR="${XDG_RUNTIME_DIR:?XDG_RUNTIME_DIR not set}/messages-native-c2"
TRACE="$TRACE_DIR/connect.trace"
CACHE_DIR="${XDG_CACHE_HOME:-$HOME/.cache}/messages-native"
DATA_DIRS=("$CACHE_DIR" "${XDG_CONFIG_HOME:-$HOME/.config}/fyne/$APP_ID"
           "${XDG_CONFIG_HOME:-$HOME/.config}/messages-native" "${XDG_DATA_HOME:-$HOME/.local/share}/messages-native")

usage() {
  echo "usage: $0 ram|e1|preflight|start|net|disk <marker>...|keychain|endcheck|cleanup" >&2
  exit 2
}

# home_encrypted: is the block device under $HOME on a crypt (LUKS) layer?
home_encrypted() {
  local source
  source=$(findmnt -no SOURCE -T "$HOME" 2>/dev/null | sed 's/\[.*//')
  lsblk -no TYPE -s "$source" 2>/dev/null | grep -qx crypt
}

# snapshots: counts that must be equal before and after the run (E2). A count
# that cannot be read is reported as such, never as 0.
snapshots() {
  local configs
  configs=$(snapper --csvout --no-headers list-configs 2>/dev/null | grep -c . || true)
  echo "snapper configs: $configs"
  if [[ $configs -gt 0 ]]; then
    echo "snapper snapshots: $(snapper --csvout --no-headers list --all-configs 2>/dev/null | grep -c . || true)"
  fi
  local list
  if list=$(btrfs subvolume list -s /var/home 2>/dev/null); then
    echo "btrfs snapshots under /var/home: $(grep -c . <<< "$list" || true)"
  else
    echo "btrfs snapshots under /var/home: needs root; run: sudo btrfs subvolume list -s /var/home | wc -l"
  fi
}

# preflight: the gates before a run on a daily-driver phone (runbook §0.1).
cmd_ram() {
  local available_memory_mib
  available_memory_mib=$(free -m | awk 'NR == 1 && $NF == "available" { has_available = 1 } $1 == "Mem:" && has_available { print $NF }')
  [[ $available_memory_mib =~ ^[0-9]+$ ]] || { echo "available memory: unknown (stop)"; return 1; }
  echo "available memory: $available_memory_mib MiB (minimum: $MIN_AVAILABLE_MEMORY_MIB MiB)"
  if (( available_memory_mib < MIN_AVAILABLE_MEMORY_MIB )); then
    echo "available memory: insufficient (stop)"
    return 1
  fi
}

# E1 must be checked at preflight, immediately before cookie paste, and at
# endcheck. Only named zram devices satisfy the daily-driver waiver. The user's
# disk-swap waiver (runbook §0.1, E1W) is used only when C2_DISK_SWAP_WAIVER
# names its exact date: then this host's one swapfile may be active next to
# zram and is reported as waived. Any other swap, or no zram, still stops.
DISK_SWAP_WAIVER_DATE="2026-12-05"
WAIVED_SWAPFILE="/var/swap/swapfile"
cmd_e1() {
  local active_swap name zram_count=0 waived_swap=0 other_swap=0 waiver="${C2_DISK_SWAP_WAIVER:-}"
  if [[ -n $waiver && $waiver != "$DISK_SWAP_WAIVER_DATE" ]]; then
    echo "E1 disk-swap waiver: unrecognised value (stop)"
    return 1
  fi
  if ! active_swap=$(swapon --show=NAME --noheadings 2>/dev/null); then
    echo "E1 swap query unavailable (stop)"
    return 1
  fi
  while IFS= read -r name; do
    [[ -n $name ]] || continue
    if [[ $name =~ ^/dev/zram[0-9]+$ ]]; then
      zram_count=$((zram_count + 1))
    elif [[ -n $waiver && $name == "$WAIVED_SWAPFILE" ]]; then
      waived_swap=1
    else
      other_swap=1
    fi
  done <<< "$active_swap"
  echo "E1 zram devices: $zram_count"
  if [[ $zram_count -eq 0 || $other_swap -ne 0 ]]; then
    echo "E1 disk/non-zram swap: PRESENT or zram absent (stop)"
    return 1
  fi
  if [[ $waived_swap -ne 0 ]]; then
    echo "E1 disk swap: PRESENT, waived by the user on $DISK_SWAP_WAIVER_DATE (E1W; state it in the report)"
    return 0
  fi
  echo "E1 disk/non-zram swap: none"
}

cmd_preflight() {
  cmd_ram
  [[ -x "$KEYCHAIN_CHECKER" ]] || { echo "C2 keychain checker unavailable (stop)"; return 1; }
  if home_encrypted; then
    echo "full-disk encryption (home device): yes"
  else
    echo "full-disk encryption (home device): NO -> E waived under E1-E2 (state it in the report, E3)"
  fi
  cmd_e1
  snapshots
  "$KEYCHAIN_CHECKER" empty
  local cache_present=0
  if [[ -e "$CACHE_DIR" ]]; then
    echo "cache dir: PRESENT (stop: log out first)"
    cache_present=1
  else
    echo "cache dir: absent"
  fi
  [[ $cache_present -eq 0 ]]
}

# endcheck: the mandatory end sequence after Log out (runbook §3, condition G).
# Snapshot counts must equal the preflight ones (E2).
cmd_endcheck() {
  local failed=0
  snapshots
  if [[ -x "$KEYCHAIN_CHECKER" ]]; then
    if ! "$KEYCHAIN_CHECKER" empty; then failed=1; fi
  else
    echo "C2 keychain checker unavailable (stop)"
    failed=1
  fi
  if [[ -e "$CACHE_DIR" ]]; then
    echo "cache dir: PRESENT (FAIL)"
    failed=1
  else
    echo "cache dir: absent"
  fi
  local listing dumps status
  if listing=$(coredumpctl list --no-legend messages-native 2>&1); then
    dumps=$(printf '%s\n' "$listing" | grep -c . || true)
  else
    status=$?
    if [[ $status -eq 1 && $listing == "No coredumps found." ]]; then
      dumps=0 # coredumpctl exits 1 for this definite empty result.
    else
      echo "core dump check unavailable (stop)"
      failed=1
      dumps=unknown
    fi
  fi
  echo "core dumps of messages-native: $dumps"
  if [[ $dumps != 0 ]]; then failed=1; fi
  if ! cmd_e1; then failed=1; fi
  [[ $failed -eq 0 ]]
}

# start: run the release binary under strace, recording every socket() call.
# The app sets itself non-dumpable (R-PR-1), so strace cannot read connect()
# addresses; socket()'s address family is a register argument and is always
# decoded. Any internet traffic, DNS included, needs an AF_INET(6) socket.
# GODEBUG=netdns=go forces Go's own resolver: the cgo one (Fyne makes the
# binary cgo) may ask systemd-resolved over AF_UNIX, which would hide a DNS
# lookup. Never netdns=+1/+2: +2 prints host names.
cmd_start() {
  mkdir -p -m 0700 "$TRACE_DIR"
  : > "$TRACE"
  exec env GODEBUG=netdns=go strace -f -tt -e trace=socket -o "$TRACE" ./bin/messages-native
}

# net: how many internet sockets so far (AF_UNIX for D-Bus/X11 is fine).
cmd_net() {
  [[ -f "$TRACE" ]] || { echo "no trace yet: run '$0 start' first" >&2; exit 1; }
  local inet unix
  inet=$(grep -cE 'socket\(AF_INET6?,' "$TRACE" || true)
  unix=$(grep -c 'socket(AF_UNIX,' "$TRACE" || true)
  echo "internet sockets so far: $inet (local AF_UNIX sockets: $unix)"
}

# disk: is any marker readable in a file the app may write? (expect: no)
cmd_disk() {
  [[ $# -ge 1 ]] || usage
  local found=0
  for marker in "$@"; do
    for dir in "${DATA_DIRS[@]}" "$TRACE_DIR"; do
      [[ -d "$dir" ]] || continue
      if grep -rlqa --fixed-strings -- "$marker" "$dir" 2>/dev/null; then
        echo "marker #$(( found + 1 )) FOUND in plain text under $dir"
        found=$(( found + 1 ))
      fi
    done
  done
  [[ $found -eq 0 ]] && echo "markers in plain text on disk: none"
  if [[ -e "$CACHE_DIR/cache.db" ]]; then
    echo "cache.db: present ($(stat -c '%a' "$CACHE_DIR/cache.db") mode, dir $(stat -c '%a' "$CACHE_DIR"))"
  else
    echo "cache.db: absent"
  fi
}

# keychain: size of each entry, never its value (expect 0 after logout).
cmd_keychain() {
  [[ -x "$KEYCHAIN_CHECKER" ]] || { echo "C2 keychain checker unavailable (stop)"; return 1; }
  "$KEYCHAIN_CHECKER" check
}

# cleanup: remove the trace directory (it holds only socket calls).
cmd_cleanup() { rm -rf -- "$TRACE_DIR"; echo "trace removed"; }

case "${1:-}" in
  ram) cmd_ram ;;
  e1) cmd_e1 ;;
  preflight) cmd_preflight ;;
  endcheck) cmd_endcheck ;;
  start) cmd_start ;;
  net) cmd_net ;;
  disk) shift; cmd_disk "$@" ;;
  keychain) cmd_keychain ;;
  cleanup) cmd_cleanup ;;
  *) usage ;;
esac
