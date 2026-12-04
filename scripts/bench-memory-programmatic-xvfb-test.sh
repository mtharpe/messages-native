#!/usr/bin/env bash
# Non-GPU real-Fyne synthetic traversal fixture. Run through scripts/sprite.sh
# run so source is built on the Sprite under Xvfb, never on the local host.
set -euo pipefail
if [ ! -S /.sprite/api.sock ]; then
  echo 'programmatic Xvfb fixture requires the authorized Sprite environment' >&2
  exit 2
fi
umask 077

cd "$(dirname "$0")/.."
source scripts/bench-memory-proof.sh

fixture_dir=$(mktemp -d)
chmod 0700 "$fixture_dir"
fixture_pid=''
cleanup_fixture() {
  if [ -n "$fixture_pid" ]; then
    kill "$fixture_pid" 2>/dev/null || true
    wait "$fixture_pid" 2>/dev/null || true
  fi
  if [ "${BENCH_FIXTURE_KEEP:-0}" = 1 ]; then
    echo "private synthetic fixture retained: $fixture_dir" >&2
  else
    rm -rf -- "$fixture_dir"
  fi
}
trap cleanup_fixture EXIT

mkdir -m 0700 "$fixture_dir/cache" "$fixture_dir/out" "$fixture_dir/runtime"
prepare_xwd() {
  if [ -n "${BENCH_FIXTURE_XWD_BIN:-}" ] && [ -x "$BENCH_FIXTURE_XWD_BIN" ]; then
    return 0
  fi
  if command -v xwd >/dev/null; then
    BENCH_FIXTURE_XWD_BIN=$(command -v xwd)
    return 0
  fi
  command -v apt-get >/dev/null && command -v dpkg-deb >/dev/null || return 1
  (cd "$fixture_dir" && apt-get download x11-apps >/dev/null 2>&1) || return 1
  local package
  package=$(find "$fixture_dir" -maxdepth 1 -name 'x11-apps_*.deb' -print -quit)
  [ -n "$package" ] || return 1
  dpkg-deb -x "$package" "$fixture_dir/xwd-root" || return 1
  BENCH_FIXTURE_XWD_BIN="$fixture_dir/xwd-root/usr/bin/xwd"
  [ -x "$BENCH_FIXTURE_XWD_BIN" ]
}
if ! command -v xdotool >/dev/null || ! command -v import >/dev/null; then
  prepare_xwd || { echo 'read-only synthetic screenshot tool is unavailable' >&2; exit 2; }
fi
go build -o "$fixture_dir/membench" ./tools/membench
"$fixture_dir/membench" seed -dir "$fixture_dir/cache" -convs 200 -messages 2000
proof="$fixture_dir/out/run1-proof.txt"
control="$fixture_dir/out/run1-control.txt"
proof_start_files "$proof" "$control"
MEMBENCH_PROOF_FILE="$proof" MEMBENCH_PROOF_CONTROL="$control" \
  XDG_RUNTIME_DIR="$fixture_dir/runtime" \
  LIBGL_ALWAYS_SOFTWARE=1 \
  "$fixture_dir/membench" run -dir "$fixture_dir/cache" -driver programmatic \
  >"$fixture_dir/out/stdout.txt" 2>"$fixture_dir/out/stderr.txt" &
fixture_pid=$!

wait_field() {
  local key=$1 expected=$2 timeout=$3 end value
  end=$((SECONDS + timeout))
  while (( SECONDS < end )); do
    value=$(proof_value "$proof" "$key")
    [ "$(proof_value "$proof" proof_status)" != failed ] || return 1
    [ "$value" != "$expected" ] || return 0
    kill -0 "$fixture_pid" 2>/dev/null || return 1
    sleep 0.1
  done
  return 1
}

if ! wait_field list_frame 1 30; then
  echo 'programmatic Xvfb fixture never painted the synthetic list' >&2
  cat "$proof" >&2
  tail -n 12 "$fixture_dir/out/stderr.txt" >&2
  exit 1
fi
window=''
screenshots=unavailable
if command -v xdotool >/dev/null && command -v import >/dev/null; then
  end=$((SECONDS + 20))
  while [ -z "$window" ] && (( SECONDS < end )); do
    window=$(xdotool search --onlyvisible --pid "$fixture_pid" --name '^Messages$' 2>/dev/null | head -1 || true)
    sleep 0.1
  done
  [ -n "$window" ] || { echo 'synthetic Xvfb window was not mapped' >&2; exit 1; }
  colours=0
  end=$((SECONDS + 20))
  while (( colours < 100 && SECONDS < end )); do
    colours=$(import -window "$window" -format %k info: 2>/dev/null || echo 0)
    sleep 0.1
  done
  (( colours >= 100 )) || { echo 'synthetic Xvfb window did not paint' >&2; exit 1; }
  import -window "$window" "$fixture_dir/out/programmatic-list.png"
  screenshots=verified
elif [ -n "${BENCH_FIXTURE_XWD_BIN:-}" ] && [ -x "$BENCH_FIXTURE_XWD_BIN" ]; then
  sleep 1 # Xvfb root contains only this synthetic app
  "$BENCH_FIXTURE_XWD_BIN" -root -silent -out "$fixture_dir/out/programmatic-list.xwd"
  screenshots=verified_xwd
fi
proof_command "$control" start
if ! wait_field proof_status passed 540; then
  if [ "$screenshots" = verified ]; then
    import -window "$window" "$fixture_dir/out/programmatic-failed.png" 2>/dev/null || true
  elif [ "$screenshots" = verified_xwd ]; then
    "$BENCH_FIXTURE_XWD_BIN" -root -silent -out "$fixture_dir/out/programmatic-failed.xwd" 2>/dev/null || true
  fi
  echo 'programmatic Xvfb fixture did not complete viewport proof' >&2
  cat "$proof" >&2
  tail -n 12 "$fixture_dir/out/stderr.txt" >&2
  exit 1
fi
if [ "$screenshots" = verified ]; then
  import -window "$window" "$fixture_dir/out/programmatic-loaded.png"
elif [ "$screenshots" = verified_xwd ]; then
  "$BENCH_FIXTURE_XWD_BIN" -root -silent -out "$fixture_dir/out/programmatic-loaded.xwd"
fi
[ "$(proof_value "$proof" open_count)" = 10 ]
[ "$(proof_value "$proof" older_ready)" = 1 ]
[ "$(proof_value "$proof" newer_ready)" = 1 ]
[ "$(proof_value "$proof" method_version)" = programmatic-viewport-v1 ]
if [ "$screenshots" = verified ]; then
  for image in "$fixture_dir/out/programmatic-list.png" "$fixture_dir/out/programmatic-loaded.png"; do
    [ -s "$image" ] && [ "$(stat -c %a "$image")" = 600 ] || {
      echo "missing private synthetic screenshot: $image" >&2; exit 1;
    }
    [ "$(od -An -tx1 -N8 "$image" | tr -d ' \n')" = 89504e470d0a1a0a ] || {
      echo "invalid synthetic PNG: $image" >&2; exit 1;
    }
  done
fi
if [ "$screenshots" = verified_xwd ]; then
  for image in "$fixture_dir/out/programmatic-list.xwd" "$fixture_dir/out/programmatic-loaded.xwd"; do
    [ -s "$image" ] && [ "$(stat -c %a "$image")" = 600 ] || {
      echo "missing private synthetic XWD screenshot: $image" >&2; exit 1;
    }
  done
fi
printf 'programmatic Xvfb proof: opens=%s older=%s newer=%s screenshots=%s\n' \
  "$(proof_value "$proof" open_count)" "$(proof_value "$proof" older_unique)" \
  "$(proof_value "$proof" newer_unique)" "$screenshots"
