# Messages Native v1: security review (#10)

Reviewer: Security · Date: 2026-11-28 · Requirements source: `docs/security.md` (ADR-001 §8, amendment A1)
Code reviewed: GitHub `main` at `6f73d12`, plus the uncommitted working tree (the #13 per-conversation hold in `internal/app/drain.go`, the `domain/message.go` change, and `tools/membench`).

## Verdict

**Update 2026-11-28, `main` at `7ffe09b`, CI green (run 46202213756): GO for a first pre-release tag (`v0.1.0-pre.N`) once C2 is done (on a build that includes L5). C1, C3 and C4 are done.**
No MUST requirement fails in the code. What remains is one runtime check that needs a real phone, and one wiring clean-up that the release guard already enforces.

| # | Condition before the first tag | State |
|---|---|---|
| C1 | The #13 hold fix and StatusUnconfirmed (app, domain and UI together) committed with `go mod tidy`, and CI green. | **DONE**: `7ffe09b`; go.mod direct dependencies are correct (L4 closed). |
| C2 | One live run on Linux with a throwaway phone (the live-test conditions agreed for #5). Checks: (a) `strace -f -e trace=connect` shows no connection before the Connect click; (b) after pairing, sync and quit, the config and cache directories hold only `cache.db` (and the lock); (c) `grep -a` for a test message body in `cache.db` finds nothing; (d) logout removes both keychain entries (`secret-tool search service dev.messagesnative.app` is empty). | **OPEN**: needs the user and a phone (with QA). Runbook `docs/live-test-runbook.md` agreed (real keychain read by size only; `GODEBUG=netdns=go` for C2.1). Run it on a build that has the L5 fix. L5 is on `main` (`d7bc634`). The daily-driver phone is accepted with conditions A–H (safe target only, no screenshots, counts-only report, full-disk encryption waived under E1–E3 since this computer has none: zram-only swap (disk swap waived by the user on 2026-12-05, E1W in the runbook, with the residual plaintext-swap risk accepted), equal snapshot counts before and after with backups paused, the waiver stated in the report; the user accepted the added risk sentence; and the mandatory end sequence: logout, keychain 0/0, cache dir absent, coredumpctl empty, device gone on the phone). |
| C3 | macOS keychain round trip with a real-size session (R-KC-7/F2). | **DONE**: `TestLiveKeychainRoundTrip` passes in CI on macos-15 against a real (temporary) keychain. |
| C4 | `internal/ui/window.go` no longer calls `preview.New`. The binary already wires `ui.RunWith(ctrl)`; the release guard refuses a `v*` tag until the leftover preview entry point moves out of `window.go`. | **DONE**: `ee42e41` on `main` (CI 46202889716 green); the release binary no longer links `ui/preview`. |

Before a non-pre-release (public) tag, also do the Linux keyring manual tests (GNOME Keyring locked plus prompt declined, and KeePassXC with a locked database, which must give `ErrUnavailable` and never a wipe).

## Checks run

| Check | Result |
|---|---|
| `scripts/check-rules.sh` (InsecureSkipVerify, MockInit, Markdown/URI rendering, Preferences/Storage) | OK |
| `go test -race ./...` on every non-UI package (app, cache, domain, fake, gmclient, harden, session, store) | PASS |
| UI tests (`internal/ui/...`) | Not run by me (no GL headers on this host). CI is green for `1ec707e`, the engineers ran them green, and CI for `6f73d12` was still in progress at the time of review. |
| `govulncheck` v1.10.0 on the non-UI packages | No vulnerabilities. The full tree runs in the CI `security` job. |
| `gitleaks` v8.30.1, git history (5 commits) and working tree | No leaks |
| Static review: network calls only in `internal/gmclient`; files written only for the lock and the cache; no `net.Listen`; libgm logger is `Nop` (main never sets `LibgmDebug`) | OK |
| Dry-run release `46178947644`: `package-macos` ran with no Environment and signed ad-hoc | OK (confirms S1) |

## Requirements (MUST rows; SHOULD rows marked)

| ID | Status | Evidence |
|---|---|---|
| R-KC-1 | PASS | Only `session.SecretStore` (go-keyring); no file, env or preference path. |
| R-KC-2 | PASS | No fallback store; `MockInit` only in tests (check-rules); a keyring that cannot be used shows a banner for this run. |
| R-KC-3 | PASS | `classify()`; `ErrUnavailable` never deletes; `deleteSession()` is the only delete call site. |
| R-KC-4 | PASS | `saveSession` on every `SessionChanged` and on Close; banners; `TestLogoutThenCloseNeverResaves`. |
| R-KC-5 | PASS | Unpair with a timeout, then always wipe; `BannerUnpairFailed` and `BannerSessionDeleteFailed`; Log out stays available to retry. |
| R-KC-6 | PASS | `ErrCorrupt` carries no detail; a corrupt blob is deleted and the user re-pairs. |
| R-KC-7 | PASS | A 2,900-character cap enforced on every OS, with zlib compression; a real-size round trip passes on macOS in CI (C3). |
| R-KC-8 | N/A | The envelope fallback is not enabled. |
| R-LG-1 | PASS | `Nop` by default; Info cap plus field allowlist; no `Msgf` in libgm v0.2611.0. |
| R-LG-2 | PASS | Errors carry a class only (gmclient `wrapErr`, cache `classError`, session `storeError`); the UI shows fixed sentences. |
| R-LG-3 | PASS | No log file; stderr lines print only an errno. |
| R-LG-4 | PASS | `TestCanaryNeverLogged` (QR, token, body), plus the session and status canaries. |
| R-LG-5 | PASS | `Secret`, `SessionData` and `CacheKey` print `[redacted]` for every format verb and in JSON. |
| R-QR-1 | PASS | The QR exists only as an image; `TestQRIsNeverText`; the encoder error is replaced by a fixed one. |
| R-QR-2 | PASS | Dropped on success, failure, cancel and close; 6 codes at most. |
| R-CO-1 | PASS (tests) / C2 | `TestNoNetworkBeforePairingOrConnect`, `TestUnpairedStartTouchesNoNetwork`, `TestPairingWaitsForConsent`; the consent text mentions metadata. A network trace is pending (C2). |
| R-CO-2 | PASS | Auto-connect only with a saved session; consent is asked again after logout (the cache is wiped). |
| R-CO-3 | PASS (static) / C2 | No telemetry or update code; the only network code is in gmclient. |
| R-TR-1 | PASS | System CA roots, TLS 1.2 minimum, `InsecureTLS=false` (exhttp checked), check-rules grep. Proxy from the environment is approved. |
| R-IN-1 | PASS | Label and TextSegment only; no Markdown and no URI images (check-rules). |
| R-IN-2 | PASS | Nothing is clickable. |
| R-IN-3 (SHOULD) | PASS | Bidi and control characters stripped; bodies capped at 64 KiB; names at 256 runes with invisible characters removed. |
| R-IN-4 | PASS | `FuzzConvert` (520k executions, no panic). |
| R-AR-1 | PASS (tests) / C2 | Data on disk only inside the sealed cache; no Preferences or Storage (check-rules rule); `config.PreferenceKeys` is empty. The runtime file listing is pending (C2). |
| R-AR-2 | PASS | 32 bytes from `crypto/rand`, its own keychain entry, read back after it is written. |
| R-CA-1 | PASS | Stdlib HKDF with separate enc/idx labels; random 96-bit nonces. |
| R-CA-2 | PASS | Length-prefixed AAD; tests move a record to another key and to another bucket. |
| R-CA-3 | PASS | HMAC record keys; `TestCanaryScanOfCacheDirectory` (every file, before and after compaction). |
| R-CA-4 | PASS | O_NOFOLLOW, owner check and fchmod on the open handle; `TestOpenRefusesSymlinks`, `TestOpenTightensWideModes`. |
| R-CA-5 | PASS | `TestCacheKeyUnavailableIsMemoryModeAndKeepsFile`. |
| R-CA-6 | PASS | F7/F10 matrix; `TestCacheUnavailableNeverWipes`, `TestCacheKeyGoneWithFileWipes`; a recovered panic means memory mode, a check, and a wipe after 3 in a row. |
| R-CA-7 | PASS | Key, then cache, then session; `TestFatalAuthWipesInOrder`; `TestWipeRemovesWholeDirectory`; leftovers removed at startup. |
| R-CA-8 (SHOULD) | PASS | Sealed "compaction pending" flag that survives a restart; the deleted ciphertext is gone after Maintain (test). |
| R-CA-9 | PASS | Pairing binding, the 24 h and future-date rule, the crash tmp-ID check with no automatic resend, Failed and Unconfirmed wait for the user (who confirms before resending), and the per-conversation hold. All on `main` (`7ffe09b`). |
| R-CA-10 | PASS | Only metadata, text and the outbox are cached; media show as a placeholder. |
| R-CA-11 (SHOULD) | PASS | The README states the leakage, swap, freed disk blocks, full-disk encryption, and the keychain limitation. |
| R-CA-13 (SHOULD) | PASS | Length checks before slicing; `recoverCorrupt`; `TestRepeatedPanicLaunchesWipe`. |
| R-PR-1 (SHOULD) | PASS | `RLIMIT_CORE=0`, `PR_SET_DUMPABLE=0` (Linux). |
| R-PR-2 (SHOULD) | PASS | Best-effort `clear()` on blobs and keys. |
| R-PR-3 | PASS | flock with an owner and regular-file check, fallback chain, exits when no location works; `TestLockRefusesSymlink`. |
| R-PR-4 | PASS | No setuid, no listening socket, no secret in argv or env. |
| R-SC-1 | PASS | libgm pinned `v0.2611.0`; `go.sum` committed; `GOFLAGS=-mod=readonly`. |
| R-SC-2 | PASS | govulncheck in the CI `security` job and in the release `verify` job. |
| R-SC-3 (SHOULD) | PASS | `make release` uses `-trimpath -ldflags='-s -w'`. |
| R-SC-4 | PASS | gitleaks in CI (full history); `.gitignore` covers secrets and captures; GitHub secret scanning and push protection are on. |
| Pre-release check | PASS / C4 | The binary wires `ui.RunWith(ctrl)` over gmclient and `-fake` is opt-in only. The leftover `preview.New` in `window.go` is C4. |

## Repository settings and release workflows

| Setting | State | Verdict |
|---|---|---|
| Default workflow token | read; Actions cannot approve PRs | OK |
| Top-level `permissions: {}`; only `publish` writes | yes | OK |
| Every `uses:` pinned to a full SHA | yes | OK |
| Tag ruleset `protect-release-tags` (`refs/tags/v*`) | creation, update, deletion and force-push blocked; bypass: admin role | OK |
| Environment `release-macos` | required reviewer (owner), tag policy `v*.*.*`, attached on tag runs only | OK (self-review is allowed, acceptable for a single maintainer) |
| Immutable releases | enabled | OK |
| Secret scanning and push protection | enabled | OK |
| Branch ruleset `protect-main-history` | blocks deletion and force-push only | **L1**: no required status checks (accepted for now, see Findings) |
| Actions SHA pinning requirement | `sha_pinning_required: true` | OK (L2 fixed) |
| Dependabot alerts and security updates | enabled | OK (L3 fixed) |
| macOS signing secrets | none set, so the `.dmg` is ad-hoc signed | OK for a pre-release; testers see the Gatekeeper warning |

## Findings

| ID | Severity × likelihood | Finding | Fix | Owner |
|---|---|---|---|---|
| L1 | Low × Low, **ACCEPTED FOR NOW** (chief-of-staff, 2026-11-28) | `main` does not require CI. A push that has not been through CI can land on `main` and be tagged. The release still re-runs CI (`verify`), so a broken build cannot be published, but `main` itself can go red. | Deferred: required checks would block the direct-push batches the project uses today. It does not block a pre-release tag. Revisit when the project moves to pull requests; recorded as a known gap in `docs/release.md`. | release-engineer |
| L2 | Low × Low, **FIXED** | GitHub does not enforce SHA pinning, so a future unpinned `uses:` would be accepted. | Turn on "Require actions to be pinned to a full-length commit SHA" (all actions are already pinned). | release-engineer |
| L3 | Info, **FIXED** | Dependabot security updates are off. | Optional: turn on Dependabot alerts (the Go side is covered by govulncheck). | release-engineer |
| L4 | Low (hygiene), **FIXED** (7ffe09b) | In the working tree, `go.mod` marks direct dependencies (`zerolog`, `go-qrcode`, `go.mau.fi/util`, `protobuf`) as `// indirect`. It is harmless for the build, but it makes the dependency review (R-SC-1) misleading. | Run `go mod tidy` before committing C1. | go-core-engineer |
| L5 | Low × Certain, **FIXED** on `main` in `d7bc634` (verified: `startup.go` opens the cache only when paired; `wipeCache(false)` leaves no key and no file) | The app creates `cache-key` and `cache.db` while unpaired (at the first launch, before consent; it may trigger a keyring prompt) and again right after logout (`wipeAll` reopens a fresh cache). Nothing secret leaks, but logout leaves residue and C2.9 fails. | Open the disk cache only while paired: memory store when unpaired and after logout; open it after `PairingSucceeded`. | go-core-engineer |
| A1 | Accepted (F1/F11) | Same-user processes can read the keychain entries: on macOS through `/usr/bin/security`, in the Flatpak through the whole Secret Service. | Documented in the README. Revisit when the app is packaged and signed. | — |
| A2 | Accepted | gmclient deletes the session on a 401/403 from polling (same as the bridge). | Watch for a transient one during C2. | protocol-engineer |

No finding for gmclient (protocol-engineer) or for the UI (fyne-ui-engineer) beyond what earlier reviews already closed.
