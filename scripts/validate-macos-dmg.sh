#!/usr/bin/env bash
# Inspect and copy-install the universal app from a release DMG.
# Hosted macOS window launch and Gatekeeper assessment are intentionally not claimed.
# Usage: validate-macos-dmg.sh <dmg>
set -euo pipefail

if [[ $# -ne 1 ]]; then
  echo "usage: $0 <dmg>" >&2
  exit 2
fi

dmg="$1"
[[ -f "$dmg" ]]
: "${MACOS_MIN_VERSION:?set MACOS_MIN_VERSION, see release.yml}"

work="$(mktemp -d)"
mountpoint="$work/mount"
mkdir -p "$mountpoint" "$work/Applications"
mounted=false
cleanup() {
  if [[ "$mounted" == true ]]; then
    hdiutil detach -quiet "$mountpoint"
  fi
  rm -rf "$work"
}
trap cleanup EXIT

hdiutil verify "$dmg"
hdiutil attach "$dmg" -readonly -nobrowse -mountpoint "$mountpoint"
mounted=true

app="$mountpoint/Messages Native.app"
[[ -d "$app/Contents" && -x "$app/Contents/MacOS/messages-native" ]] || {
  echo "DMG is missing the Messages Native app bundle" >&2
  exit 1
}
[[ -L "$mountpoint/Applications" && "$(readlink "$mountpoint/Applications")" == /Applications ]] || {
  echo "DMG is missing its Applications install link" >&2
  exit 1
}

installed_app="$work/Applications/Messages Native.app"
ditto "$app" "$installed_app"
binary="$installed_app/Contents/MacOS/messages-native"
lipo -verify_arch arm64 x86_64 "$binary"
minimum="$(/usr/libexec/PlistBuddy -c 'Print :LSMinimumSystemVersion' "$installed_app/Contents/Info.plist")"
[[ "$minimum" == "$MACOS_MIN_VERSION" ]] || {
  echo "DMG declares macOS $minimum; expected $MACOS_MIN_VERSION" >&2
  exit 1
}
codesign --verify --deep --strict "$installed_app"

echo "DMG mounts, contains a copy-installable universal app, and passes signature integrity checks."
echo "GUI launch and Gatekeeper assessment were not tested on hosted macOS; see docs/release.md."
