#!/usr/bin/env bash
# Builds "Messages Native.app" (universal arm64 + x86_64) and wraps it in a .dmg.
# Signing modes, chosen by which environment variables are set:
#   none of them      ad-hoc signature only. Gatekeeper warns, see docs/release.md.
#   MACOS_CERT_P12_BASE64, MACOS_CERT_PASSWORD, MACOS_SIGN_IDENTITY
#                     Developer ID signature with the hardened runtime.
#   + APPLE_API_KEY_P8_BASE64, APPLE_API_KEY_ID, APPLE_API_ISSUER_ID
#                     also notarizes and staples the .dmg.
# Usage: package-macos.sh <version> <arm64-binary> <amd64-binary> <output-dir>
set -euo pipefail

if [[ $# -ne 4 ]]; then
  echo "usage: $0 <version> <arm64-binary> <amd64-binary> <output-dir>" >&2
  exit 2
fi
version="$1" arm64_binary="$2" amd64_binary="$3" out_dir="$4"

MIN_MACOS="${MACOS_MIN_VERSION:?set MACOS_MIN_VERSION, see release.yml}"
readonly MIN_MACOS
readonly APP_NAME="Messages Native"
icon_png="packaging/icons/dev.messagesnative.app.png"
bundle_version="${version%%-*}" # CFBundle versions take digits and dots only

work="$(mktemp -d)"
keychain="$work/signing.keychain-db"
cleanup() {
  if [[ -f "$keychain" ]]; then
    security delete-keychain "$keychain" || true
  fi
  rm -rf "$work"
}
trap cleanup EXIT

app="$work/dmg/${APP_NAME}.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources" "$out_dir"

# Refuse a binary that would not start on the minimum supported macOS.
for binary in "$arm64_binary" "$amd64_binary"; do
  minos="$(otool -l "$binary" | awk '/LC_BUILD_VERSION/ {f=1} f && /minos/ {print $2; exit}')"
  if [[ "$minos" != "$MIN_MACOS" ]]; then
    echo "package-macos: $binary targets macOS '$minos', expected $MIN_MACOS" >&2
    exit 1
  fi
done

lipo -create -output "$app/Contents/MacOS/messages-native" "$arm64_binary" "$amd64_binary"
chmod 0755 "$app/Contents/MacOS/messages-native"

icon_file=""
if [[ -f "$icon_png" ]]; then
  iconset="$work/app.iconset"
  mkdir -p "$iconset"
  for size in 16 32 128 256 512; do
    sips -z "$size" "$size" "$icon_png" --out "$iconset/icon_${size}x${size}.png" >/dev/null
    sips -z "$((size * 2))" "$((size * 2))" "$icon_png" --out "$iconset/icon_${size}x${size}@2x.png" >/dev/null
  done
  iconutil -c icns "$iconset" -o "$app/Contents/Resources/AppIcon.icns"
  icon_file="AppIcon"
else
  echo "package-macos: no icon at $icon_png yet, packing without it" >&2
fi

sed -e "s/@VERSION@/${bundle_version}/g" -e "s/@MIN_MACOS@/${MIN_MACOS}/g" \
  -e "s/@ICON_FILE@/${icon_file}/g" packaging/macos/Info.plist.in >"$app/Contents/Info.plist"
plutil -lint "$app/Contents/Info.plist"

identity="-"
sign_flags=(--force)
if [[ -n "${MACOS_CERT_P12_BASE64:-}" ]]; then
  : "${MACOS_CERT_PASSWORD:?}" "${MACOS_SIGN_IDENTITY:?}"
  keychain_password="$(uuidgen)"
  printf '%s' "$MACOS_CERT_P12_BASE64" | base64 --decode >"$work/cert.p12"
  security create-keychain -p "$keychain_password" "$keychain"
  security set-keychain-settings -lut 1800 "$keychain"
  security unlock-keychain -p "$keychain_password" "$keychain"
  # Passwords go through argv: acceptable on GitHub-hosted runners only, never self-hosted.
  security import "$work/cert.p12" -k "$keychain" -P "$MACOS_CERT_PASSWORD" -T /usr/bin/codesign
  rm -f "$work/cert.p12"
  security set-key-partition-list -S apple-tool:,apple: -s -k "$keychain_password" "$keychain" >/dev/null
  security list-keychains -d user -s "$keychain" login.keychain-db
  identity="$MACOS_SIGN_IDENTITY"
  sign_flags+=(--options runtime --timestamp --keychain "$keychain")
else
  echo "package-macos: no Developer ID certificate, signing ad-hoc" >&2
fi

codesign "${sign_flags[@]}" --sign "$identity" "$app"
codesign --verify --deep --strict "$app"

ln -s /Applications "$work/dmg/Applications"
dmg="$out_dir/messages-native_${version}_macos_universal.dmg"
# hdiutil sometimes fails with "Resource busy" on hosted runners, so retry.
for attempt in 1 2 3; do
  if hdiutil create -volname "$APP_NAME" -srcfolder "$work/dmg" -ov -format UDZO "$dmg"; then
    break
  fi
  if [[ "$attempt" -eq 3 ]]; then
    echo "package-macos: hdiutil failed 3 times" >&2
    exit 1
  fi
  sleep 5
done

if [[ "$identity" != "-" ]]; then
  codesign "${sign_flags[@]}" --sign "$identity" "$dmg"
fi

if [[ "$identity" != "-" && -n "${APPLE_API_KEY_P8_BASE64:-}" ]]; then
  : "${APPLE_API_KEY_ID:?}" "${APPLE_API_ISSUER_ID:?}"
  printf '%s' "$APPLE_API_KEY_P8_BASE64" | base64 --decode >"$work/api-key.p8"
  xcrun notarytool submit "$dmg" --key "$work/api-key.p8" \
    --key-id "$APPLE_API_KEY_ID" --issuer "$APPLE_API_ISSUER_ID" --wait
  xcrun stapler staple "$dmg"
fi

echo "wrote $dmg"
