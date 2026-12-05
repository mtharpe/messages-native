# Optional: builds and tests on a Fly.io Sprite (maintainers' tooling)

> **Optional contributor tooling.** This page describes the current maintainers' own remote
> build setup on Fly.io. You do not need it, a Fly.io account or access to the
> `tharpe-technology` organization to build, run, test or release Messages Native: the public
> path is plain `go build` / `go test` (or `make`), described in the README under
> **Build from source and run**, and GitHub Actions CI. Nothing in the app or its installers
> depends on it.

For the maintainers, Go builds, test suites and other heavy commands run on the Sprite
`messages-native` (org `tharpe-technology`), not on the dev machine. CI on GitHub Actions is
unchanged.

## One command

```sh
scripts/sprite.sh test     # sync the working tree (uncommitted work included), make test -race under xvfb
scripts/sprite.sh core     # same sync, make core
scripts/sprite.sh check    # gofmt + vet + check-rules + core + test (what CI runs)
scripts/sprite.sh run 'go test -race -run TestFoo ./internal/ui'   # any command in the synced tree
```

The script exits non-zero when the remote command fails. Typical run: about 15 s warm.

## What gets copied

Only what git would track (tracked plus untracked-not-ignored files). `.git/`, `bin/`, caches,
`.agentsroom/`, `.mcp.json` and everything in `.gitignore` (`.env.*`, `*.pem`, `*.key`) stay local.
The tree lands in `/home/sprite/work`, wiped and rebuilt on each sync. The Go build cache lives in
`~/.cache` and survives, so repeat runs are fast.
The Sprite never runs `git clone`/`fetch`: GitHub access is SSH-only (standing rule) and the
Sprite holds no keys, so the tree always arrives through the sync.

## Stays local (distrobox `claude`)

Anything that needs the local desktop GUI, keychain, GPU or the real phone: the #18 live run,
the real-GL memory reading in #16 (`make bench-memory`), keychain tests, `make run`.
Use `distrobox enter claude -- env PATH=/usr/local/bin:/usr/bin:/bin bash -c 'cd <repo> && ...'`.

## Sprite specifics

- Ubuntu 26.04, 8 CPUs, 15 GB RAM, user `sprite` with passwordless sudo.
- Go `$(cat .go-version)` is installed in `/usr/local/go`, linked from `~/.local/bin` (ahead of the
  image's own Go 1.27.3 on `PATH`). Fyne headers and `xvfb` come from `scripts/install-linux-build-deps.sh`.
- The `sprite` user holds `CAP_DAC_OVERRIDE`, so a test that expects a `chmod 0500` directory to deny
  access (`TestOpenUnreadableDirIsUnavailable`) cannot pass there by default. `scripts/sprite.sh`
  drops `dac_override` and `dac_read_search` with `setpriv` for test runs. Running `make test` by
  hand on the Sprite without that fails exactly that one test.
- Network egress is the Sprite default policy (GitHub, Go proxy and `dl.google.com` work).

## Rebuild from scratch

`scripts/sprite.sh setup` is idempotent: creates the Sprite if missing, syncs the tree, installs Go and the
headers, then takes a checkpoint. Needs the `sprite` CLI (`sprite org auth`).

## Roll back

Run both only after the user explicitly confirms; they are never automatic.

- A bad environment change: `sprite restore <version> -o tharpe-technology -s messages-native`
  (`sprite checkpoint list` to see them; v2 is "Go 1.27.4 + Fyne/xvfb deps").
  Restore discards everything written after the checkpoint.
- Drop the whole thing: `sprite destroy -o tharpe-technology -s messages-native` (irreversible),
  then `scripts/sprite.sh setup`.
- Nothing in the repo depends on the Sprite; deleting `scripts/sprite.sh` and this file reverts it.

## Cost and watch points

A Sprite bills while it is running and sleeps when idle; the filesystem and checkpoints are kept.
Watch: Go or Fyne version drift against `.go-version` (re-run `setup` after changing it), and the
`apt` headers if `install-linux-build-deps.sh` changes.
