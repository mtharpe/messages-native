#!/usr/bin/env bash
set -euo pipefail

script=$(realpath "$(dirname "$0")/bench-memory-programmatic-xvfb-test.sh")
test_dir=$(mktemp -d)
trap 'rm -rf -- "$test_dir"' EXIT
mkdir "$test_dir/bin"
for name in apt-get dpkg-deb go xwd; do
  cat >"$test_dir/bin/$name" <<'SH'
#!/usr/bin/env bash
printf 'called\n' >>"$BENCH_HOST_GUARD_MARKER"
exit 99
SH
  chmod 0700 "$test_dir/bin/$name"
done

status=0
output=$(env PATH="$test_dir/bin:$PATH" BENCH_HOST_GUARD_MARKER="$test_dir/called" \
  BENCH_FIXTURE_XWD_BIN= BENCH_FIXTURE_KEEP=0 bash "$script" 2>&1) || status=$?
[ "$status" -eq 2 ] && [[ $output == *'requires the authorized Sprite environment'* ]] &&
  [ ! -e "$test_dir/called" ] || {
    echo "host fixture guard failed: status=$status output=$output" >&2
    exit 1
  }
echo 'programmatic Sprite-only guard: OK'
