#!/usr/bin/env bash
# Fails when Go source contains a pattern forbidden by docs/security.md.
set -euo pipefail

SOURCE_DIRS=(cmd internal)
for dir in "${SOURCE_DIRS[@]}"; do
  if [[ ! -d "$dir" ]]; then
    echo "check-rules: source directory '$dir' is missing; run from the repo root" >&2
    exit 2
  fi
done

status=0

forbid() {
  local description="$1" pattern="$2"
  shift 2
  local hits grep_status=0
  hits=$(grep -rnE --include='*.go' "$@" -e "$pattern" "${SOURCE_DIRS[@]}") || grep_status=$?
  if [[ $grep_status -gt 1 ]]; then
    echo "check-rules: grep failed (exit $grep_status) while checking: $description" >&2
    exit 2
  fi
  if [[ -n "$hits" ]]; then
    echo "FORBIDDEN ($description):"
    echo "$hits"
    status=1
  fi
}

forbid "TLS verification disabled, R-TR-1" 'InsecureSkipVerify|VerifyPeerCertificate'
forbid "keyring mock outside tests, R-KC-2" 'MockInit' --exclude='*_test.go'
forbid "remote content rendering, R-IN-1" 'FromMarkdown|ParseMarkdown|ImageFromURI'
# Contact photos (ADR §13): untrusted image bytes are decoded only by
# internal/avatar with direct jpeg/png calls, never through the global decoder
# registry, never by Fyne, and never fetched from a URL.
forbid "global image decoder registry, R-IN-5" 'image\.Decode(Config)?\(|image\.RegisterFormat' --exclude='*_test.go'
forbid "Fyne decoding image bytes, R-IN-5" 'NewImageFromReader|NewImageFromResource|NewImageFromFile' --exclude='*_test.go'
forbid "remote avatar fetch, R-CO-3" 'DownloadAvatar|AvatarURL|AvatarUrl'
# Fyne Preferences/Storage put data on disk (R-AR-1, F6): only the one file
# that reads the allow-list config.PreferenceKeys may touch them.
forbid "Fyne Preferences/Storage outside internal/ui/preferences.go, R-AR-1" '\.Preferences\(\)|\.Storage\(\)' --exclude='preferences.go'

if [[ $status -eq 0 ]]; then
  echo "check-rules: OK"
fi
exit $status
