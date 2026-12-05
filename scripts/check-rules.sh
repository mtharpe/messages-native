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
forbid "remote avatar fetch, R-CO-3" 'DownloadAvatar|AvatarURL|AvatarUrl|GetContactThumbnail'
# Google-account pairing (ADR §14.5, R-GA-9): the confirmation emoji is drawn
# locally; libgm's GetEmojiSVG builds a fonts.gstatic.com URL (R-CO-3).
forbid "remote pairing emoji image, R-GA-9" 'GetEmojiSVG'
# Google account cookies may reach only the Google Messages hosts (R-GA-5, T15):
# libgm's proxy hook and transport are set in one file, and no other HTTP
# client exists. exhttp's WithProxy/WithDial reset HTTPProxy, so they are fenced too.
forbid "HTTP transport or proxy set outside internal/gmclient/transport_guard.go, R-GA-5" 'HTTPProxy|TransportOverride|\.WithProxy\(|\.WithDial(Timeout)?\(|\.Transport *=|Transport: ' --exclude='transport_guard.go' --exclude='*_test.go' --exclude-dir=gaia-spike
forbid "HTTP client outside libgm, R-GA-5/R-CO-3" 'http\.DefaultClient|http\.(Get|Head|Post|PostForm)\(|http\.Client\{' --exclude='*_test.go'
# Fyne Preferences/Storage put data on disk (R-AR-1, F6): only the one file
# that reads the allow-list config.PreferenceKeys may touch them.
forbid "Fyne Preferences/Storage outside internal/ui/preferences.go, R-AR-1" '\.Preferences\(\)|\.Storage\(\)' --exclude='preferences.go'
# Spike #26 handles whole-Google-account cookies: it must stay out of every
# build except an explicit `-tags gaiaspike`, and no build/release path may set it.
GAIA_SPIKE_DIR=cmd/gaia-spike
GAIA_SPIKE_TAG='//go:build gaiaspike'
if [[ -d "$GAIA_SPIKE_DIR" ]]; then
  while IFS= read -r -d '' file; do
    if [[ "$(head -n 1 "$file")" != "$GAIA_SPIKE_TAG" ]]; then
      echo "FORBIDDEN (gaia spike file without '$GAIA_SPIKE_TAG' on line 1, #26):"
      echo "$file"
      status=1
    fi
  done < <(find "$GAIA_SPIKE_DIR" -name '*.go' -print0)
fi
tag_hits=$(grep -rn 'gaiaspike' .github scripts packaging Makefile 2>/dev/null | grep -v '^scripts/check-rules.sh:' || true)
if [[ -n "$tag_hits" ]]; then
  echo "FORBIDDEN (gaiaspike tag in a build, CI or release path, #26):"
  echo "$tag_hits"
  status=1
fi

if [[ $status -eq 0 ]]; then
  echo "check-rules: OK"
fi
exit $status
