#!/usr/bin/env bash
# Packs the Linux binary into a reproducible tar.gz (fixed order, owner and mtime).
# Usage: package-tarball.sh <version> <arch> <binary> <output-dir>
set -euo pipefail

if [[ $# -ne 4 ]]; then
  echo "usage: $0 <version> <arch> <binary> <output-dir>" >&2
  exit 2
fi
version="$1" arch="$2" binary="$3" out_dir="$4"

epoch="${SOURCE_DATE_EPOCH:-$(git log -1 --format=%ct)}"
name="messages-native_${version}_linux_${arch}"
icon="packaging/icons/dev.messagesnative.app.png"

stage="$(mktemp -d)"
trap 'rm -rf "$stage"' EXIT

mkdir -p "$stage/$name" "$out_dir"
chmod 0755 "$stage/$name"
install -m 0755 "$binary" "$stage/$name/messages-native"
install -m 0644 LICENSE README.md packaging/linux/dev.messagesnative.app.desktop "$stage/$name/"
if [[ -f "$icon" ]]; then
  install -m 0644 "$icon" "$stage/$name/"
else
  echo "package-tarball: no icon at $icon yet, packing without it" >&2
fi

tar --sort=name --mtime="@${epoch}" --owner=0 --group=0 --numeric-owner \
  -C "$stage" -cf - "$name" | gzip -n -9 >"$out_dir/$name.tar.gz"
echo "wrote $out_dir/$name.tar.gz"
