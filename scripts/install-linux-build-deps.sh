#!/usr/bin/env bash
# Installs the C headers Fyne needs on a Debian/Ubuntu CI runner (docs/architecture.md §3.5).
# Pass "xvfb" as the first argument to also install the virtual display used by the UI tests.
set -euo pipefail

packages=(gcc libgl1-mesa-dev xorg-dev libxkbcommon-dev libwayland-dev)
if [[ "${1:-}" == "xvfb" ]]; then
  packages+=(xvfb)
fi

sudo apt-get update
sudo apt-get install -y --no-install-recommends "${packages[@]}"
