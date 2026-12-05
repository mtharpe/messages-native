#!/usr/bin/env bash
# Exercise preflight stop conditions on the Sprite without touching a real keychain.
set -euo pipefail

test_dir=$(mktemp -d)
trap 'rm -rf -- "$test_dir"' EXIT
mkdir -p "$test_dir/home" "$test_dir/cache" "$test_dir/bin" "$test_dir/scripts"
cp scripts/live-c2-check.sh "$test_dir/scripts/live-c2-check.sh"
export XDG_RUNTIME_DIR="$test_dir"
export XDG_CACHE_HOME="$test_dir/cache"
export HOME="$test_dir/home"

cat > "$test_dir/free" <<'SH'
#!/usr/bin/env bash
printf '               total        used        free      shared  buff/cache   available\n'
printf 'Mem:           16000        1000        1000           0        2000        3000\n'
SH
cat > "$test_dir/swapon" <<'SH'
#!/usr/bin/env bash
case ${C2_TEST_SWAP:-zram} in
  disk) printf '/dev/zram0\n/var/swap/swapfile\n' ;;
  disk-only) echo /var/swap/swapfile ;;
  other-disk) printf '/dev/zram0\n/var/swap/swapfile\n/dev/sda2\n' ;;
  error) exit 2 ;;
  none) exit 0 ;;
  *) echo /dev/zram0 ;;
esac
SH
cat > "$test_dir/bin/c2-keychain" <<'SH'
#!/usr/bin/env bash
printf "keychain entry 'bound session': 0 bytes\nkeychain entry 'bound cache-key': 0 bytes\n"
printf "keychain entry 'legacy session': 0 bytes\nkeychain entry 'legacy cache-key': 0 bytes\n"
SH
chmod +x "$test_dir/free" "$test_dir/swapon" "$test_dir/bin/c2-keychain"
export PATH="$test_dir:$PATH"

bash "$test_dir/scripts/live-c2-check.sh" preflight >/dev/null
if C2_TEST_SWAP=disk bash "$test_dir/scripts/live-c2-check.sh" preflight >/dev/null; then
  echo "preflight accepted disk swap" >&2
  exit 1
fi
for swap_case in error none; do
  if C2_TEST_SWAP="$swap_case" bash "$test_dir/scripts/live-c2-check.sh" e1 >/dev/null; then
    echo "E1 accepted $swap_case swap state" >&2
    exit 1
  fi
done
# The user's disk-swap waiver (E1W) lets disk swap through only when named exactly.
C2_TEST_SWAP=disk C2_DISK_SWAP_WAIVER=2026-12-05 bash "$test_dir/scripts/live-c2-check.sh" preflight >/dev/null
for waiver in yes 2026-12-06 true; do
  if C2_TEST_SWAP=disk C2_DISK_SWAP_WAIVER="$waiver" bash "$test_dir/scripts/live-c2-check.sh" e1 >/dev/null; then
    echo "E1 accepted disk swap under waiver value $waiver" >&2
    exit 1
  fi
done
for swap_case in error disk-only other-disk; do
  if C2_TEST_SWAP="$swap_case" C2_DISK_SWAP_WAIVER=2026-12-05 bash "$test_dir/scripts/live-c2-check.sh" e1 >/dev/null; then
    echo "E1 accepted $swap_case swap state under the waiver" >&2
    exit 1
  fi
done
mkdir "$XDG_CACHE_HOME/messages-native"
if bash "$test_dir/scripts/live-c2-check.sh" preflight >/dev/null; then
  echo "preflight accepted an existing cache" >&2
  exit 1
fi
rmdir "$XDG_CACHE_HOME/messages-native"

cat > "$test_dir/coredumpctl" <<'SH'
#!/usr/bin/env bash
if [[ ${C2_TEST_COREDUMP:-empty} == empty ]]; then
  echo 'No coredumps found.' >&2
  exit 1
fi
echo 'No coredumps found.' >&2 # Same text with exit 2 must still fail.
exit 2
SH
chmod +x "$test_dir/coredumpctl"
bash "$test_dir/scripts/live-c2-check.sh" endcheck >/dev/null
if C2_TEST_SWAP=disk bash "$test_dir/scripts/live-c2-check.sh" endcheck >/dev/null; then
  echo "endcheck accepted disk swap" >&2
  exit 1
fi
C2_TEST_SWAP=disk C2_DISK_SWAP_WAIVER=2026-12-05 bash "$test_dir/scripts/live-c2-check.sh" endcheck >/dev/null
if C2_TEST_SWAP=error bash "$test_dir/scripts/live-c2-check.sh" endcheck >/dev/null; then
  echo "endcheck accepted failed swap query" >&2
  exit 1
fi
if C2_TEST_COREDUMP=error bash "$test_dir/scripts/live-c2-check.sh" endcheck >/dev/null; then
  echo "endcheck accepted unavailable coredumpctl" >&2
  exit 1
fi
echo "preflight/endcheck gates: RAM, swap, cache, and core-dump failures handled"
