#!/usr/bin/env bash
# Validate and launch-smoke-test the Linux installers without using real accounts.
# Usage: validate-linux-release-artifacts.sh <tar.gz> <flatpak>
set -euo pipefail

if [[ $# -ne 2 ]]; then
  echo "usage: $0 <tar.gz> <flatpak>" >&2
  exit 2
fi

tarball="$1"
flatpak_bundle="$2"
[[ -f "$tarball" && -f "$flatpak_bundle" ]]

work="$(mktemp -d)"
log="$work/launch.log"
export XDG_DATA_HOME="$work/xdg-data"
export XDG_CONFIG_HOME="$work/xdg-config"
mkdir -p "$XDG_DATA_HOME" "$XDG_CONFIG_HOME"
cleanup() { rm -rf "$work"; }
trap cleanup EXIT

mapfile -t members < <(tar -tzf "$tarball")
(( ${#members[@]} > 0 )) || { echo "empty tarball" >&2; exit 1; }
root="${members[0]%%/*}"
[[ -n "$root" ]] || { echo "invalid tarball root" >&2; exit 1; }
for member in "${members[@]}"; do
  case "$member" in
    "$root"|"$root"/*) ;;
    *) echo "unexpected tarball path: $member" >&2; exit 1 ;;
  esac
  case "/$member/" in
    */../*|*/./*) echo "unsafe tarball path: $member" >&2; exit 1 ;;
  esac
done
while IFS= read -r entry; do
  case "${entry:0:1}" in
    -|d) ;;
    *) echo "unsupported tarball entry type: ${entry:0:1}" >&2; exit 1 ;;
  esac
done < <(tar -tvzf "$tarball")

for required in messages-native LICENSE README.md dev.messagesnative.app.desktop; do
  if ! printf '%s\n' "${members[@]}" | grep -Fxq "$root/$required"; then
    echo "tarball is missing $required" >&2
    exit 1
  fi
done

tar -xzf "$tarball" -C "$work"
binary="$work/$root/messages-native"
[[ -x "$binary" ]] || { echo "tarball binary is not executable" >&2; exit 1; }
if ldd "$binary" | tee "$work/ldd.txt" | grep -Fq 'not found'; then
  echo "tarball binary has unresolved shared libraries" >&2
  exit 1
fi

launch_smoke() {
  local label="$1"
  shift
  # The quoted command is interpreted by the inner bash with positional arguments.
  # shellcheck disable=SC2016
  if ! xvfb-run --auto-servernum bash -euo pipefail -c '
    log="$1"
    shift
    "$@" >"$log" 2>&1 &
    app_pid=$!
    cleanup() { kill "$app_pid" 2>/dev/null || true; wait "$app_pid" 2>/dev/null || true; }
    trap cleanup EXIT
    for _ in {1..20}; do
      if xdotool search --onlyvisible --name "^Messages$" >/dev/null 2>&1; then
        exit 0
      fi
      if ! kill -0 "$app_pid" 2>/dev/null; then
        cat "$log" >&2
        exit 1
      fi
      sleep 1
    done
    cat "$log" >&2
    echo "application window did not appear within 20 seconds" >&2
    exit 1
  ' _ "$log" "$@"; then
    echo "$label launch smoke failed" >&2
    return 1
  fi
  echo "$label launch smoke passed (fake backend, Xvfb)"
}

launch_smoke "tar.gz" "$binary" --fake

flatpak remote-add --user --if-not-exists flathub https://dl.flathub.org/repo/flathub.flatpakrepo
flatpak install --user --noninteractive --assumeyes --bundle "$flatpak_bundle"
runtime="$(flatpak info --user --show-runtime dev.messagesnative.app)"
[[ "$runtime" == org.freedesktop.Platform/* ]] || {
  echo "unexpected Flatpak runtime: $runtime" >&2
  exit 1
}
launch_smoke "Flatpak" flatpak run --user dev.messagesnative.app --fake
