# Test strategy and acceptance template

Owner: QA. Status: v1, written against ADR-001 (Go + libgm + Fyne). Refine as code lands.

## 1. Principles
- Test behaviour, not only code. Every feature is verified once through its real entry point (`make run`), not just unit tests.
- No test touches the real Google service or the user's real keychain by default. Live-protocol tests are manual/opt-in (see 4.5).
- Security rules from AGENTS.md are tested, not assumed (section 5).

## 2. Test pyramid

| Layer | What | Tooling | Runs |
|---|---|---|---|
| Unit | `domain`, `app`, `store`, `session` logic: conversation ordering, unread counts, message state machine, redaction | `go test ./...` with `-race`; table tests | every push, Linux + macOS |
| Port contract | One shared suite every `domain.Messenger` implementation must pass (`internal/fake` and `gmclient` via fixtures) | `internal/messengertest` package | every push |
| Protocol fixtures | `gmclient` mapping libgm events/protobufs to domain types. Recorded, **scrubbed** payloads in `testdata/` replayed through the mapper | golden files, `go test -update` flag reviewed by QA | every push |
| Integration | `app` + `fake` Messenger + in-memory store + fake keyring: pair, receive, send, reconnect, unpair | `go test -tags integration` | every push |
| UI smoke | Fyne `test` package (headless driver): widgets render, list selects, send button disabled on empty, `fyne.Do` discipline | `fyne.io/fyne/v2/test` | every push |
| Real-app smoke | Launch the real binary on a virtual display (Linux: xvfb; macOS: runner session), assert it starts, shows pairing screen, exits cleanly | script + screenshot artifact | CI nightly + release |
| Manual acceptance | Pairing with a real phone, real send/receive | checklist in 6 | before each release |

## 3. Key test cases (v1)

Main path
1. First launch shows pairing screen, no network traffic before user consents (assert zero dial attempts on the fake transport).
2. QR pairing success stores session in keychain; restart restores it without re-pairing.
3. Conversation list loads, sorted by last activity; selecting one loads its messages.
4. Incoming message appears live, unread badge updates. (Desktop notification is out of scope for v1.)
5. Send text: optimistic "sending" then "sent"; failure shows "failed" with retry.
6. Unpair/logout clears the keychain entry and in-memory data.

Edge cases
- Empty state, 10k-message conversation (scroll performance, no UI freeze), very long message, emoji/RTL/combining characters, MMS/media placeholder, group chat, unknown sender, duplicate/out-of-order events, clock skew.
- Network drop mid-send, reconnect with backoff, phone offline, session revoked from the phone (must return to pairing, not crash loop), libgm protocol error/unknown field (degrade, don't panic).
- No keyring available: fail closed, re-pair each launch, **no file fallback** (assert no session file is ever written).
- Callbacks from libgm goroutines: run UI tests with `-race`; fail the build if UI is mutated outside `fyne.Do`.

Regression
- Every bug gets a failing test first, named `TestRegression_<ticket>`, kept forever.
- Golden fixtures are the early warning for upstream libgm changes: a version bump PR must pass fixtures and the manual pairing check.

## 4. Mocks, fixtures, data
4.1 `internal/fake` is the Messenger test double: scriptable (inject events, errors, latency).
4.2 Fake keyring: `zalando/go-keyring` `MockInit()` for success; an erroring variant for the no-keyring path.
4.3 Fixtures: captured from a throwaway Google account only, scrubbed of numbers, names, tokens, then committed under `internal/gmclient/testdata/`. Never commit real data (AGENTS.md).
4.4 Clock and randomness injected, no `time.Sleep` in tests.
4.5 Live tests: build tag `live`, need env vars in `.env` (gitignored), never in CI.

## 5. Security tests (from AGENTS.md)
- Secrets: scan repo and logs for tokens/AuthData; test logger redaction on a seeded fake token. Add `gitleaks` in CI.
- At rest (amended by ADR A1): message data on disk ONLY inside the encrypted cache (bbolt, AES-GCM sealed records, key in keychain). Run the integration suite with a temp HOME and scan the whole directory for seeded plaintext: only the cache file may exist, and `strings cache.db` must show none. Without a keychain, nothing at all on disk.
- Keychain only: session never in a file, env var or log.
- Consent: no network before consent (see case 1). No telemetry: test dials only the allowlisted libgm hosts.
- Transit: TLS enforced, no `InsecureSkipVerify` (static check via `staticcheck`/grep rule).
- Dependency: `govulncheck`, licence check (AGPL consequence recorded in ADR).

## 6. Acceptance-criteria template (use per ticket)

```
Ticket: #<n> <title>
Scope: <one sentence>
Preconditions: <OS, fixtures, account state>

Acceptance criteria (each one checkable, Given/When/Then):
 AC1  Given ... When ... Then ...
 AC2  ...
Out of scope: ...

Non-functional: performance bound / no UI blocking / race-free / no new data on disk
Security check: tokens, consent, logging (tick the relevant items from section 5)
Platforms: [ ] Linux  [ ] macOS
Evidence required from dev: tests added (names), `make test` output, screenshots for UI
QA verdict: PASS / FAIL
 Steps run, expected vs actual, logs/screenshots, repro steps for each failure
```

Definition of done for any ticket: tests added at the right layer, `go test -race ./...` green on both OSes, lint clean, no new secret/disk write, README/run contract still accurate, QA verdict PASS.

## 7. CI matrix (proposal, to confirm with architect)
- OS: `ubuntu-latest` (install gcc, libgl1-mesa-dev, xorg-dev; use xvfb for smoke), `macos-latest` (Xcode CLT present; must be macOS 13 or later). Also macOS Intel if runners allow.
- Go: the version pinned in `.go-version` (1.27.4) only, plus latest stable as non-blocking.
- Jobs: `lint` (gofmt, go vet, staticcheck), `test` (race, coverage), `security` (govulncheck, gitleaks), `build` (cgo build per OS), `smoke` (nightly).
- Gate: lint + test + security + build must pass to merge. Coverage floor: report at first, then enforce about 70% on `domain`/`app`/`store`/`session` (UI excluded).
- Cache the Go build and module caches; cgo builds of Fyne are slow.

## 9. Cache, offline, sync, memory cases (ADR amendment A1, ticket #12, #13, #16)

Encrypted cache (#12)
- Round-trip, paging, tmp-ID replacement by the real ID.
- Wrong key or corrupt file: wipe and rebuild, no crash, no stale data shown.
- A record swapped between keys/slots fails authentication.
- Caps: 200 conversations, 2,000 messages each, 128 MB. Eviction drops the oldest, never the newest; test just under, at and over each cap.
- File mode 0600 in a 0700 directory; a second process cannot open the cache (bbolt lock); HKDF key separation and AAD binding (bucket + record key) checked by tampering tests.
- Accepted leakage only: counts, timestamps, approximate sizes. No IDs, names, numbers or text.
- Canary: seed a unique plaintext string, then assert `strings cache.db` (and the whole data dir) does not contain it.

Wipe
- Logout: key, then file, then session all gone (assert order and end state; simulate a crash between steps and assert nothing readable remains).
- "Clear local cache": cache gone, session kept, no re-pair.
- Fatal auth error: wipes.

Offline
- Launch with no network shows the cached list in 1 s or less (measure, fail above).
- Reading works offline. Composing offline queues the message; delivery on reconnect in FIFO order, no duplicates.
- A queued item survives restart.
- An item older than 24 h is never auto-sent: it becomes Failed with Resend and Delete (use an injected clock).

Sync
- Reconnect merges by message ID; no duplicates, no reorder.
- IsOld replays do not notify.
- A message deleted on the phone disappears from the cache.

No keychain
- Cache is memory-only, banner shown, nothing on disk (directory scan).

Memory (#16, owned by QA)
- Linux: PSS from `/proc/<pid>/smaps_rollup`. Scenario: 200 cached conversations, 10 threads opened, 1,000 messages scrolled. Pass if 150 MB or less; after 10 min idle, 140 MB or less (was 120 MB until 2026-11-30, #25; 120 MB is now a stretch goal). Regression above 10 % of baseline fails.
- macOS: `footprint` or `vmmap -summary` as the equivalent, same thresholds, reported separately.
- Run 3 times and take the median. Record the baseline in `docs/benchmarks.md`. Compare against a Chrome tab on messages.google.com and record that too, since it is the selling point.

## 8. Decisions from the architect (docs/architecture.md §10)
1. `internal/messengertest.Run(t, newMessenger)` is part of #3. The fake must pass it under `-race`. `gmclient` runs it only with build tag `integration` and `GM_LIVE=1` on a throwaway phone, so never in CI (#5).
2. The owner of #5 (gmclient adapter) owns fixtures. Synthetic gmproto messages built in test code come first. Captures from a throwaway account only when unavoidable, scrubbed of numbers, names, message text and keys. QA reviews the scrubbing before commit.
3. No git remote yet, so the CI host is the user's call. #2 delivers a draft GitHub Actions workflow (ubuntu + macos, xvfb), disabled until a host is chosen. CI is not a blocker.
4. Notifications are out of scope for v1. Later they go behind a `domain.Notifier` port with a fake. Drop notification test cases from v1 acceptance (section 3, case 4).
5. Platforms: macOS 13+ per docs/architecture.md §10.5 (Go 1.27.4 pinned in `.go-version`) (arm64, amd64), Linux amd64 (arm64 best effort). `make test` includes `-race`.
Acceptance rules are the ones in ADR section 8, enforced as written.
