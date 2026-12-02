#!/usr/bin/env bash
# Focused artifact-gate check. Run on an authorized Sprite; no benchmark runs.
set -euo pipefail

SOURCE=$(realpath "$(dirname "$0")/bench-memory.sh")
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
mkdir -p "$TMP/repo/scripts" "$TMP/tools"
cp "$SOURCE" "$TMP/repo/scripts/bench-memory.sh"
git -C "$TMP/repo" init -q -b main
git -C "$TMP/repo" add scripts/bench-memory.sh
git -C "$TMP/repo" -c user.name=Fixture -c user.email=fixture@example.invalid -c commit.gpgsign=false commit -qm fixture
SHA=$(git -C "$TMP/repo" rev-parse HEAD)

BIN="$TMP/membench"
printf '#!/bin/sh\nprintf verified-copy\n' >"$BIN"
chmod 700 "$BIN"
DIGEST=$(sha256sum "$BIN")
DIGEST=${DIGEST%% *}
TRACE="$TMP/go-calls"
cat >"$TMP/tools/go" <<'STUB'
#!/bin/sh
printf '%s\n' "$*" >>"$TEST_TRACE"
if [ "$1" != version ] || [ "$2" != -m ]; then
  echo 'unexpected Go command' >&2
  exit 99
fi
printf '\tbuild\tvcs.revision=%s\n\tbuild\tvcs.modified=false\n' "$TEST_REVISION"
STUB
chmod 700 "$TMP/tools/go"

run_check() {
  local candidate=$1 digest=$2 revision=$3
  : >"$TRACE"
  STATUS=0
  OUTPUT=$(cd "$TMP/repo" && env PATH="$TMP/tools:$PATH" TMPDIR="$TMP" TEST_TRACE="$TRACE" TEST_REVISION="$revision" \
    BENCH_ARTIFACT_ONLY=1 BENCH_BIN="$BIN" BENCH_CANDIDATE_SHA="$candidate" \
    BENCH_BIN_SHA256="$digest" scripts/bench-memory.sh --verify-artifact 2>&1) || STATUS=$?
}

expect_failure() {
  local class=$1
  [ "$STATUS" -eq 2 ] && [ "$OUTPUT" = "bench-memory: artifact validation failed: $class" ] || {
    echo "unexpected failure: exit=$STATUS output=$OUTPUT" >&2
    exit 1
  }
}

run_check "$SHA" "$DIGEST" "$SHA"
[ "$STATUS" -eq 0 ] && [ "$OUTPUT" = "bench-memory: artifact verified for $SHA" ] || {
  echo "valid artifact rejected: exit=$STATUS output=$OUTPUT" >&2
  exit 1
}
[ "$(wc -l <"$TRACE")" -eq 1 ] && grep -q '^version -m ' "$TRACE" || {
  echo 'artifact verification ran an unexpected Go command' >&2
  exit 1
}
[ ! -e "$TMP/repo/bench-results" ] || { echo 'verification created benchmark output' >&2; exit 1; }

run_check "$SHA" "0000000000000000000000000000000000000000000000000000000000000000" "$SHA"
expect_failure 'binary SHA-256 mismatch'

run_check "$SHA" "$DIGEST" "0000000000000000000000000000000000000000"
expect_failure 'binary VCS revision is missing, modified or mismatched'

run_check "0000000000000000000000000000000000000000" "$DIGEST" "$SHA"
expect_failure 'candidate SHA does not match main checkout'

touch "$TMP/repo/dirty"
run_check "$SHA" "$DIGEST" "$SHA"
expect_failure 'candidate checkout is not clean'
rm "$TMP/repo/dirty"

# Source only the validation functions, then swap the original file. The
# executable selected for seed/run must still be the validated private copy.
sed '$d' "$TMP/repo/scripts/bench-memory.sh" >"$TMP/functions.sh"
(cd "$TMP/repo" && env PATH="$TMP/tools:$PATH" TMPDIR="$TMP" TEST_TRACE="$TRACE" TEST_REVISION="$SHA" \
  BENCH_ARTIFACT_ONLY=1 BENCH_BIN="$BIN" BENCH_CANDIDATE_SHA="$SHA" \
  BENCH_BIN_SHA256="$DIGEST" bash -c '
    source "$1"
    verify_artifact >/dev/null
    [ "$BIN" != "$BENCH_BIN" ] || exit 20
    [ "$(stat -c %a "$ARTIFACT_DIR")" = 700 ] || exit 21
    printf "#!/bin/sh\nprintf replaced-source\\n" >"$BENCH_BIN"
    chmod 700 "$BENCH_BIN"
    [ "$("$BIN")" = verified-copy ] || exit 22
  ' "$TMP/repo/scripts/bench-memory.sh" "$TMP/functions.sh") || {
  echo 'artifact source swap changed the selected executable' >&2
  exit 1
}
if compgen -G "$TMP/membench-artifact-*" >/dev/null; then
  echo 'private artifact copy survived script cleanup' >&2
  exit 1
fi

echo 'bench-memory artifact gate: OK'
