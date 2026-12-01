#!/usr/bin/env bash
# Empty-session, no-phone C2.1 preflight on the Sprite. Prints counts only.
set -euo pipefail

CHECK_SECONDS=35
command -v strace >/dev/null || { echo "strace unavailable" >&2; exit 1; }
mkdir -p bin
make build >/dev/null

umask 077
check_dir=$(mktemp -d /dev/shm/messages-native-c2.XXXXXX)
trap 'rm -rf -- "$check_dir"' EXIT
mkdir "$check_dir/home" "$check_dir/runtime"

set +e
timeout "${CHECK_SECONDS}s" env HOME="$check_dir/home" \
  XDG_RUNTIME_DIR="$check_dir/runtime" GODEBUG=netdns=go \
  strace -f -e trace=socket -o "$check_dir/socket.trace" ./bin/messages-native \
  >"$check_dir/app.out" 2>&1
app_status=$?
set -e

internet_sockets=$(grep -cE 'socket\(AF_INET6?,' "$check_dir/socket.trace" || true)
echo "app exit status: $app_status (124 means the consent window stayed open for ${CHECK_SECONDS}s)"
echo "internet sockets before consent: $internet_sockets"
echo "app output lines: $(wc -l < "$check_dir/app.out")"
[[ $app_status -eq 124 && $internet_sockets -eq 0 ]]
