#!/usr/bin/env bash
# Fixture test for create-release-evidence.sh and verify-release-evidence.sh, in the
# Linux-only mode (RELEASE_MACOS=false, v1) and the Linux + macOS mode. No network.
# Usage: bash scripts/release-evidence-test.sh
set -euo pipefail

scripts="$(cd "$(dirname "$0")" && pwd -P)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

readonly VERSION="1.0.0"
export EVIDENCE_COMMIT=0123456789abcdef0123456789abcdef01234567
export EVIDENCE_REF=refs/tags/v1.0.0
export EVIDENCE_VERSION="$VERSION"
export EVIDENCE_REPOSITORY=owner/messages-native
export EVIDENCE_RUN_ID=42
export EVIDENCE_RUN_ATTEMPT=1
export EVIDENCE_WORKFLOW=release

tarball="messages-native_${VERSION}_linux_amd64.tar.gz"
flatpak="messages-native_${VERSION}_linux_amd64.flatpak"
dmg="messages-native_${VERSION}_macos_universal.dmg"
failures=0

# fixture <name> <with-macos-assets:true|false> <with-macos-summary:true|false>
fixture() {
  local dir="$work/$1"
  mkdir -p "$dir/dist" "$dir/validation"
  printf 'tarball' >"$dir/dist/$tarball"
  printf 'flatpak' >"$dir/dist/$flatpak"
  jq -n --arg tarball "$tarball" --arg flatpak "$flatpak" \
    '{platform:"linux", artifacts:{tarball:$tarball, flatpak:$flatpak},
      checks:{archiveContents:"passed", sharedLibraries:"passed",
        tarballInstallAndWindowLaunch:"passed", flatpakInstallAndWindowLaunch:"passed"}}' \
    >"$dir/validation/linux-validation.json"
  if [[ "$2" == true ]]; then
    printf 'dmg' >"$dir/dist/$dmg"
  fi
  if [[ "$3" == true ]]; then
    jq -n --arg dmg "$dmg" \
      '{platform:"macos", artifacts:{dmg:$dmg},
        checks:{imageMount:"passed", appCopyInstall:"passed", universalArchitectures:"passed",
          minimumOS:"passed", signatureIntegrity:"passed"}}' \
      >"$dir/validation/macos-validation.json"
  fi
  echo "$dir"
}

create() { RELEASE_MACOS="$2" "$scripts/create-release-evidence.sh" "$1/dist" "$1/validation" "$1/evidence" >/dev/null 2>&1; }
verify() { RELEASE_MACOS="$2" "$scripts/verify-release-evidence.sh" "$1/dist" "$1/evidence" "$VERSION" >/dev/null 2>&1; }

pass() { echo "ok   $1"; }
fail() { echo "FAIL $1" >&2; failures=$((failures + 1)); }
expect_ok() { if "${@:2}"; then pass "$1"; else fail "$1"; fi; }
expect_fail() { if "${@:2}"; then fail "$1"; else pass "$1"; fi; }

# Linux only (v1).
d="$(fixture linux-only false false)"
expect_ok "linux-only: create" create "$d" false
expect_ok "linux-only: verify" verify "$d" false
if [[ "$(wc -l <"$d/evidence/SHA256SUMS")" -eq 2 ]] && ! grep -q macos "$d/evidence/SHA256SUMS"; then
  pass "linux-only: SHA256SUMS has the two Linux files only"
else
  fail "linux-only: SHA256SUMS has the two Linux files only"
fi
if jq -e '.platforms == ["linux"] and (.subjects | length) == 2 and
  ([.validation[].platform]) == ["linux"]' "$d/evidence/provenance.json" >/dev/null; then
  pass "linux-only: provenance records platforms [linux] and two subjects"
else
  fail "linux-only: provenance records platforms [linux] and two subjects"
fi
expect_fail "linux-only evidence: verify refuses macOS mode" verify "$d" true

d="$(fixture stray-dmg true false)"
expect_fail "linux-only: create refuses a stray DMG" create "$d" false
d="$(fixture stray-summary false true)"
expect_fail "linux-only: create refuses a macOS summary" create "$d" false

d="$(fixture extra-file false false)"
expect_ok "extra-file: create" create "$d" false
printf 'x' >"$d/dist/$dmg"
expect_fail "linux-only: verify refuses an extra file in the release directory" verify "$d" false

d="$(fixture tampered false false)"
expect_ok "tampered: create" create "$d" false
printf 'changed' >"$d/dist/$flatpak"
expect_fail "linux-only: verify refuses a changed installer" verify "$d" false

d="$(fixture platforms false false)"
expect_ok "platforms: create" create "$d" false
jq '.platforms = ["linux","macos"]' "$d/evidence/provenance.json" >"$d/provenance.tmp"
mv "$d/provenance.tmp" "$d/evidence/provenance.json"
expect_fail "linux-only: verify refuses a manifest whose platforms field was changed" verify "$d" false

# Linux and macOS (the later signed release).
d="$(fixture both true true)"
expect_ok "linux+macos: create" create "$d" true
expect_ok "linux+macos: verify" verify "$d" true
expect_fail "linux+macos evidence: verify refuses Linux-only mode" verify "$d" false
d="$(fixture missing-dmg false true)"
expect_fail "linux+macos: create refuses a missing DMG" create "$d" true
d="$(fixture missing-summary true false)"
expect_fail "linux+macos: create refuses a missing macOS summary" create "$d" true

# The switch itself fails closed.
d="$(fixture switch false false)"
expect_fail "create refuses RELEASE_MACOS unset" env -u RELEASE_MACOS \
  "$scripts/create-release-evidence.sh" "$d/dist" "$d/validation" "$d/evidence" 2>/dev/null
expect_fail "create refuses RELEASE_MACOS=yes" create "$d" yes
expect_ok "switch: create" create "$d" false
expect_fail "verify refuses RELEASE_MACOS unset" env -u RELEASE_MACOS \
  "$scripts/verify-release-evidence.sh" "$d/dist" "$d/evidence" "$VERSION" 2>/dev/null
expect_fail "verify refuses RELEASE_MACOS=True" verify "$d" True

if [[ "$failures" -ne 0 ]]; then
  echo "$failures release evidence check(s) failed" >&2
  exit 1
fi
echo "release evidence checks passed"
