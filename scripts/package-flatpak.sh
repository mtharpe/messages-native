#!/usr/bin/env bash
# Wraps the already-built Linux binary in a single-file Flatpak bundle.
# It does not rebuild the app, so the bundle carries the same binary as the tar.gz.
# Needs flatpak and flatpak-builder, and network access to Flathub for the runtime.
# Usage: package-flatpak.sh <version> <arch> <binary> <output-dir>
set -euo pipefail

if [[ $# -ne 4 ]]; then
  echo "usage: $0 <version> <arch> <binary> <output-dir>" >&2
  exit 2
fi
version="$1" arch="$2" binary="$3" out_dir="$4"

app_id="dev.messagesnative.app"
flathub_repo="https://dl.flathub.org/repo/flathub.flatpakrepo"
manifest="packaging/linux/flatpak/${app_id}.yml"
icon="packaging/icons/${app_id}.png"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

stage="$work/stage"
mkdir -p "$stage" "$out_dir"
install -m 0755 "$binary" "$stage/messages-native"
install -m 0644 "packaging/linux/${app_id}.desktop" "$stage/"
if [[ -f "$icon" ]]; then
  install -m 0644 "$icon" "$stage/${app_id}.png"
else
  echo "package-flatpak: no icon at $icon yet, building without it" >&2
fi

# Source paths in a manifest are relative to the manifest, so build from the stage copy.
cp "$manifest" "$stage/"
flatpak remote-add --user --if-not-exists flathub "$flathub_repo"
flatpak-builder --user --force-clean --disable-rofiles-fuse \
  --install-deps-from=flathub --default-branch=stable \
  --repo="$work/repo" "$work/build" "$stage/${app_id}.yml"

bundle="$out_dir/messages-native_${version}_linux_${arch}.flatpak"
flatpak build-bundle "$work/repo" "$bundle" "$app_id" stable --runtime-repo="$flathub_repo"
echo "wrote $bundle"
