#!/usr/bin/env bash
# Focused, keychain-free C2 RAM gate test. Run on the Sprite.
set -euo pipefail

test_dir=$(mktemp -d)
trap 'rm -rf -- "$test_dir"' EXIT
export XDG_RUNTIME_DIR="$test_dir"
cat > "$test_dir/free" <<'SH'
#!/usr/bin/env bash
printf '               total        used        free      shared  buff/cache   available\n'
printf 'Mem:           16000        1000        1000           0        2000        %s\n' "$C2_AVAILABLE_MIB"
SH
chmod +x "$test_dir/free"

if C2_AVAILABLE_MIB=2559 PATH="$test_dir:$PATH" bash scripts/live-c2-check.sh ram >/dev/null; then
  echo "RAM gate accepted 2559 MiB" >&2
  exit 1
fi
C2_AVAILABLE_MIB=2560 PATH="$test_dir:$PATH" bash scripts/live-c2-check.sh ram >/dev/null
echo "RAM gate: 2559 MiB refused, 2560 MiB accepted"
