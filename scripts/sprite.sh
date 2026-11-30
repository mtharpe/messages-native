#!/usr/bin/env bash
# Runs builds and tests on the project's Fly.io Sprite instead of this machine (docs/sprite-dev.md).
#
#   scripts/sprite.sh test     sync the working tree, then `make test` (-race) under xvfb  [default]
#   scripts/sprite.sh core     sync, then `make core` (non-UI packages only)
#   scripts/sprite.sh check    sync, then gofmt + vet + check-rules + core + test
#   scripts/sprite.sh run CMD  sync, then any shell command in the synced tree
#   scripts/sprite.sh sync     only copy the working tree
#   scripts/sprite.sh setup    idempotent: create the sprite, install Go and the Fyne headers
#
# Only the files git would track (tracked plus untracked-not-ignored) are copied, so .git,
# build output, caches and anything in .gitignore (.env*, *.pem, *.key) never leave this machine.
set -euo pipefail

SPRITE_ORG="${SPRITE_ORG:-tharpe-technology}"
SPRITE_NAME="${SPRITE_NAME:-messages-native}"
REMOTE_WORK_DIR="${REMOTE_WORK_DIR:-/home/sprite/work}"   # synced working tree, rebuilt on every sync

# The remote tree is deleted with rm -rf on every sync, so the target must be a known subdirectory
# of the sprite user's home. Refuse anything else (empty, /, $HOME, quotes) before it can run.
case "$REMOTE_WORK_DIR" in
  /home/sprite/?*) ;;
  *) echo "refusing REMOTE_WORK_DIR=$REMOTE_WORK_DIR (must be a subdirectory of /home/sprite)" >&2; exit 2 ;;
esac
case "$REMOTE_WORK_DIR" in *..*|*\'*|*\"*|*" "*) echo "refusing REMOTE_WORK_DIR with .., quotes or spaces" >&2; exit 2 ;; esac

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
go_version="$(tr -d '[:space:]' < "$repo_root/.go-version")"
# sha256 of go${go_version}.linux-amd64.tar.gz from https://go.dev/dl/?mode=json. Update with .go-version.
go_sha256="7226736c2339719cda28fbf3a54d71aa63bcefe376e98cef00034268dab24840"

sprite_exec() {
  sprite exec -o "$SPRITE_ORG" -s "$SPRITE_NAME" "$@"
}

# `bash -l` prints harmless "bind: warning" lines from the sprite's .bashrc; hide only those.
remote() {
  sprite_exec --no-stdin --dir "$REMOTE_WORK_DIR" -- bash -lc "$1" 2> >(grep -v 'bind: warning' >&2)
}

require_cli() {
  command -v sprite >/dev/null || { echo "sprite CLI not found (curl -fsSL https://sprites.dev/install.sh | sh; sprite org auth)" >&2; exit 1; }
}

setup() {
  require_cli
  if ! sprite list -o "$SPRITE_ORG" | grep -qx "$SPRITE_NAME"; then
    sprite create --skip-console -o "$SPRITE_ORG" "$SPRITE_NAME"
  fi
  # No git clone on the Sprite: GitHub is SSH-only (standing rule) and the Sprite holds no keys.
  # The tree is synced instead, and the dependency script runs from it.
  sync_tree
  sprite_exec --no-stdin -- bash -lc "
    set -euo pipefail
    cd /tmp && curl -fsSL -o go.tgz https://dl.google.com/go/go${go_version}.linux-amd64.tar.gz
    echo '${go_sha256}  go.tgz' | sha256sum -c -
    sudo rm -rf /usr/local/go && sudo tar -C /usr/local -xzf go.tgz && rm go.tgz
    mkdir -p ~/.local/bin
    ln -sf /usr/local/go/bin/go ~/.local/bin/go
    ln -sf /usr/local/go/bin/gofmt ~/.local/bin/gofmt
    $REMOTE_WORK_DIR/scripts/install-linux-build-deps.sh xvfb
    go version
  " 2> >(grep -v 'bind: warning' >&2)
  sprite checkpoint create -o "$SPRITE_ORG" -s "$SPRITE_NAME" --comment "setup: Go ${go_version}, Fyne headers, xvfb"
}

sync_tree() {
  require_cli
  local count
  count="$(cd "$repo_root" && git ls-files -co --exclude-standard -z | tr -cd '\0' | wc -c)"
  # Files deleted locally but still tracked would make tar fail; skip anything not on disk.
  (cd "$repo_root" && git ls-files -co --exclude-standard -z \
      | while IFS= read -r -d '' path; do [ -e "$path" ] && printf '%s\0' "$path"; done \
      | grep -zvE -e '^\.agentsroom/' -e '^\.mcp\.json$' \
          -e '(^|/)\.env($|\.)' -e '\.(pem|key|p12|authdata)$' -e '(^|/)id_(rsa|ed25519|ecdsa)' \
      | tar --null -T - -czf -) \
    | sprite_exec --stdin -- bash -c "rm -rf '$REMOTE_WORK_DIR' && mkdir -p '$REMOTE_WORK_DIR' && tar -xzf - -C '$REMOTE_WORK_DIR'" \
      2> >(grep -v 'bind: warning' >&2)
  echo "sync candidates: ${count} paths to ${SPRITE_NAME}:${REMOTE_WORK_DIR}"
}

# The sprite user holds CAP_DAC_OVERRIDE, so tests that expect a chmod-0500 directory to deny
# access cannot fail there (TestOpenUnreadableDirIsUnavailable). Drop the capability for the run.
drop_dac='setpriv --inh-caps=-dac_override,-dac_read_search --ambient-caps=-dac_override,-dac_read_search --bounding-set=-dac_override,-dac_read_search'
env_prefix='export PATH=$HOME/.local/bin:$PATH GOFLAGS=-mod=readonly'

run_checked() {
  # MCP/exec transports can hide the exit status, so print it explicitly and fail on it here.
  local out status
  out="$(remote "$env_prefix; $1; echo \"__exit=\$?\"" | tee /dev/stderr)"
  status="$(printf '%s\n' "$out" | sed -n 's/^__exit=//p' | tail -1)"
  [ "$status" = "0" ] || { echo "FAILED on the sprite (exit ${status:-unknown})" >&2; exit 1; }
}

cmd="${1:-test}"
case "$cmd" in
  setup) setup ;;
  sync)  sync_tree ;;
  core)  sync_tree; run_checked 'make core' ;;
  test)  sync_tree; run_checked "$drop_dac xvfb-run -a make test" ;;
  check) sync_tree
         run_checked 'test -z "$(gofmt -l cmd internal)" && make vet check-rules core'
         run_checked "$drop_dac xvfb-run -a make test" ;;
  run)   shift; sync_tree; run_checked "$drop_dac xvfb-run -a bash -c $(printf '%q' "$*")" ;;
  *)     sed -n '2,10p' "${BASH_SOURCE[0]}" >&2; exit 2 ;;
esac
