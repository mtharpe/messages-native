# Messages Native

A native Google Messages client for Linux and macOS, written in Go with [Fyne](https://fyne.io).
No Electron and no webview. You pair it with the Google Messages app on your phone by scanning
a QR code, and the phone stays the SMS/RCS endpoint.

## Product

- **Works and looks like Google Messages for Web:** conversation list on the left, thread
  on the right, chat bubbles, composer at the bottom, light and dark modes. It is not
  affiliated with Google and uses none of Google's logos or branding.
- **The point is memory:** a native binary instead of a browser tab or an Electron wrapper.
  The target is ≤ 150 MB of memory in normal use (see `docs/architecture.md` §11.7).
- **Fast and offline:** messages are cached on disk, encrypted, so the app opens instantly
  and you can read, and write messages that are sent later, without your phone or the
  network.

Design: [`docs/architecture.md`](docs/architecture.md). Security model: [`docs/security.md`](docs/security.md).

## Run

```sh
make run
```

That is the single command. On an immutable distro (Fedora Silverblue/Kinoite, Bazzite...),
run it inside the toolbox or distrobox that has the prerequisites below, for example
`distrobox enter <box> -- make run`.

Other targets: `make build` (binary in `bin/`), `make release` (stripped, `-trimpath`),
`make test` (`go test -race ./...`), `make vet`, `make check-rules`, `make vuln`, `make secrets`,
and `make core` / `make test-core` for the non-UI packages only (these need no GL headers).

For UI work without a phone: `go run ./cmd/messages-native -fake` runs the app on an in-memory
fake backend (no network, no keychain, nothing kept on disk). Only one real instance runs at a
time; a second one exits with "Messages Native is already running."

## Prerequisites

Go **1.27.4** (see `.go-version`; 1.27 or newer) and a C compiler (Fyne uses cgo and OpenGL).

| OS | Install |
|---|---|
| Fedora | `sudo dnf install golang gcc mesa-libGL-devel libXcursor-devel libXrandr-devel libXinerama-devel libXi-devel libXxf86vm-devel` |
| Debian / Ubuntu | `sudo apt install golang gcc libgl1-mesa-dev xorg-dev` |
| macOS 13+ | `xcode-select --install`, then Go from go.dev or Homebrew |

Supported targets: Linux amd64 (arm64 best effort), and macOS 13 or later on arm64 and amd64.

## Privacy and security

- No password. Pairing is done by QR code; the session keys live only in the OS keychain
  (Secret Service on Linux, Keychain on macOS). Without a keychain, the session is not saved
  and you pair again on each launch.
- Messages are cached on disk only in an encrypted file (AES-256-GCM, with the key in the OS
  keychain) under your user cache directory. Someone with the file but not the key can see
  how many conversations and messages there are, how many contact photos are cached, their
  timestamps and their sizes, but no names, numbers, photos or text. Logging out, or "Clear
  local cache", destroys the key first and then deletes the file. Without a keychain, nothing
  is cached on disk. On Linux, consider excluding `~/.cache` from backups. Decrypted messages
  in memory can still end up in swap or hibernation images, and disks (SSDs in particular) can
  keep freed blocks of old cache files. Turn on full-disk encryption (LUKS, FileVault) to cover
  both.
- Known limitation: the keychain entries can be read by any program running as your user
  without a prompt. On macOS this is because they are written through `/usr/bin/security`; on
  Linux it is true of any unlocked keyring, and the Flatpak build can reach your whole Secret
  Service keyring. Only run software you trust under the same user account.
- Nothing goes on the network before you click **Connect** on the pairing screen. Traffic then
  goes through Google's servers to your phone (TLS, plus end-to-end payload encryption with the
  pairing keys). Google can see metadata such as who is talking to whom, and when.
- No telemetry, no crash reporting, no update check.

## Caveats

This app uses the unofficial Google Messages for Web protocol through
[libgm](https://github.com/mautrix/gmessages) (pinned in `go.mod`). Google can change that protocol
at any time, and using an unofficial client may go against Google's terms of service.

## Licence

AGPL-3.0 (see [`LICENSE`](LICENSE)), required by libgm. If you distribute a binary, you must
also offer its source code.

## Working on it

This project was started from AgentsRoom. The architecture decisions and the security rules
the agents must follow are in `AGENTS.md`. The code is local: push it to the git host you prefer.
