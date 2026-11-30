# Messages Native: threat model and security requirements (v1)

Author: Security · Date: 2026-11-28 · Status: accepted by the Architect, including amendment A1 (encrypted message cache, ADR §11). F7–F10 are resolved in §11.6. Security approved #11 on 2026-11-28.
Builds on ADR-001 §8 (`docs/architecture.md`) and `docs/protocol-findings.md`. It does not change the stack.
Ticket #10 (security review) is checked against this file. Each requirement has an ID so reviews can cite it.

## 1. Assets

| Asset | Where it lives | Sensitivity | If it leaks |
|---|---|---|---|
| `AuthData` (AES/HMAC keys, ECDSA `RefreshKey`, Tachyon token, device IDs) | OS keychain, plus process memory | **Critical** | An attacker can read and send the user's SMS/RCS until the device is unpaired from the phone |
| Pairing QR URL (embeds the AES/HMAC keys) | Pairing screen memory, for about 30 s per refresh | **Critical** while it is valid | The pairing can be hijacked or its traffic decrypted |
| Cache master key (`cache-key` keychain entry) | OS keychain, plus process memory | **Critical** | Together with `cache.db`, it exposes every cached message |
| Message bodies, contact names, phone numbers | Process memory, and sealed in `cache.db` (AES-256-GCM, ADR §11) | High (personal data) | Privacy breach |
| `cache.db` file without the key | `UserCacheDir/messages-native/` | Low to Medium | Leaks counts, timestamps and sizes only (the leakage accepted in ADR §11.3) |
| Outbox (queued messages not yet sent) | Sealed in `cache.db` | High | Privacy breach, or a stale message sent by surprise |
| Conversation/participant IDs | Memory | Medium (they can contain phone numbers) | Metadata leak |
| Window size and other UI preferences | Fyne preferences file | Low | None |

## 2. Trust boundaries and data flow

```
[User] -> Fyne UI -> app/Controller -> gmclient(libgm) --TLS + AES-CTR/HMAC--> Google relay --> Phone
                          |
                     session.SecretStore -> OS keychain (Secret Service over D-Bus / macOS Keychain)
```
Untrusted inputs: everything that arrives from the relay (message text, names, alerts, protobuf),
the keychain blob read back at launch, and any libgm upgrade (supply chain).

## 3. Threats (STRIDE-lite)

| # | Threat | Likelihood | Impact | Covered by |
|---|---|---|---|---|
| T1 | Network attacker (MITM, rogue Wi-Fi) | Low | High | TLS with system roots + libgm payload crypto: R-TR-* |
| T2 | Google relay sees metadata (who, when, size), not payloads | Certain | Medium | Accepted; disclosed on the consent screen: R-CO-1 |
| T3 | Stolen or shared laptop, disk read offline | Medium | Critical | Secrets only in the keychain, message data only inside the sealed cache: R-KC-*, R-AR-*, R-CA-*. Swap and hibernation images are out of scope (README recommends full-disk encryption) |
| T11 | Cache tampering: records swapped, moved or rolled back, or the file planted or replaced | Low | Medium | AAD binding R-CA-2, key check R-CA-6. Rollback by a same-user attacker is out of scope (T8) |
| T12 | Cache wiped by mistake (locked keyring read as "key missing"), or deleted messages recoverable from free pages | Medium | Medium | R-CA-6, R-CA-8 |
| T4 | Secrets leak through logs, crash output, bug reports or test fixtures | **High** (this is the most likely failure) | Critical | R-LG-*, R-SC-4 |
| T5 | Malicious message content: remote image/link fetch (tracking pixel, IP leak), spoofing via bidi characters, oversized payload DoS | Medium | Medium | R-IN-* |
| T6 | QR shoulder-surfing, screenshots or logging of the QR | Low | Critical | R-QR-* |
| T7 | Compromised or modified libgm/dependency | Low | Critical | R-SC-* |
| T8 | Another process running as the same user reads the keychain item or the process memory | Medium | Critical | **Out of scope** for v1 (same-user code execution owns the session on both OSes). Partial hardening: R-PR-1/2. Known gap on macOS: §5 F1 |
| T9 | Session loss or a stale paired device (wrong delete/keep logic, two instances racing on token refresh) | Medium | Medium | R-KC-5/6, R-PR-3 |
| T10 | Network traffic before consent, or to any host libgm does not need (pre-pair `FetchConfig`, a remote avatar or group-photo URL fetch, update check). Contact photos may come only inline from the phone over the paired relay (ADR §13) | Medium | High (breaks the AGENTS.md rule) | R-CO-* |

## 4. Requirements checklist

MUST = blocks merge. SHOULD = a ticket with a reason is needed to skip it. The owner ticket is in brackets.

### Keychain / session (R-KC) [#4, #6]
- [ ] **R-KC-1 MUST**: the `AuthData` blob is stored only through `session.SecretStore` (go-keyring), under service `dev.messagesnative.app`. No file, env var, Fyne preference or temp file ever holds it, even briefly or for a "migration".
- [ ] **R-KC-2 MUST**: fail closed. If the keyring is unavailable (no Secret Service, locked and the user declined, D-Bus error), the session lives in memory for this run only and a banner explains why. There is no fallback store of any kind. `keyring.MockInit()` appears only in `_test.go` files (a grep rule in CI).
- [ ] **R-KC-3 MUST**: `SecretStore` tells apart `ErrNotFound` (unpaired), `ErrUnavailable` (keyring not usable) and other errors. **Only** an explicit logout, a fatal auth error (`ListenFatalError` with keys rejected or permission denied, `RevokePairData`, `GaiaLoggedOut`) or an unparseable blob may call `Delete()`. A transient keyring error never deletes anything and never starts a new pairing silently.
- [ ] **R-KC-4 MUST**: the blob is re-saved on every `SessionChanged`. If that save fails, the app shows a banner ("session will not survive restart") and does not hide the failure.
- [ ] **R-KC-5 MUST**: logout runs in a fail-safe order: try `Unpair` with a timeout, then **always** `Delete()` and `store.Clear()`, even if `Unpair` failed (offline). In that case, tell the user to remove the device from the phone (Messages > Device pairing).
- [ ] **R-KC-6 MUST**: a blob from the keychain that cannot be parsed counts as corrupt. Delete it and re-pair. Error messages never include its bytes (no `%v`/`%s`/`%q` of the blob, no `json` error text that wraps the data).
- [ ] **R-KC-7 MUST** (ADR §3.9): the keychain holds base64(zlib(AuthData)). #4 must round-trip a real-size blob on a Mac. go-keyring's darwin backend has its own size limit (`ErrSetDataTooBig`).
- [ ] **R-KC-8 MUST, only if the envelope fallback of ADR §3.9 is turned on.** Under envelope encryption, a 256-bit data key lives in the keychain and the session is an AES-256-GCM file:
  - The key is created only after a successful keychain `Save`. With no keyring, nothing is written: no file and no in-memory key put on disk (R-KC-2).
  - The key comes from `crypto/rand`, and each save uses a fresh random 96-bit nonce. The AAD is `"dev.messagesnative.app/session/v1"`, so the file cannot be swapped or downgraded.
  - The file lives in a per-user app data directory with mode 0700 and the file itself has mode 0600. It is written atomically: a temp file in the same directory, `fsync`, `rename`. It is opened with `O_NOFOLLOW`.
  - Delete removes the **key first** (crypto-shredding), then the file. If deleting the key fails, it is reported and not ignored.
  - If the key is missing and the file is present, or GCM authentication fails, the session counts as corrupt (R-KC-6): delete the file and re-pair, and never log the error details. If the file is missing and the key is present, the app is unpaired: delete the key.
  - This does not change F1: the data key is as readable as the blob was today.

### Logging and diagnostics (R-LG) [#5, #6, all]
- [ ] **R-LG-1 MUST**: libgm gets `zerolog.Nop()` by default. Updated after the #5 audit: an Info cap alone is NOT enough, because libgm logs decrypted payloads, long-poll blocks and response bodies at Warn and Error (protocol-findings §7). With debug on, libgm output also goes through an allowlist writer that keeps only `level`, `time`, `message` and `component`. Every libgm upgrade re-checks that libgm still has no `Msgf` and no `Msg(fmt.Sprintf…)` (0 of them in v0.2611.0), because the `message` field is kept. Original text: With debug on, libgm is capped at `Info`, and its Info/Warn call sites are audited once for content fields before the cap is approved (the owner of #5 lists any that print IDs, phone numbers or payloads).
- [ ] **R-LG-2 MUST**: our logs never contain the QR URL, `AuthData` or any field of it, tokens, cookies, message bodies, contact names, phone numbers or raw participant IDs. Use one `redact` helper (for example, the last 4 characters of an ID's hash). Log error **types and classes**, not raw libgm or HTTP error strings, which can quote response bodies.
- [ ] **R-LG-3 MUST**: debug output goes to stderr only. The app never creates a log file unless the user passes an explicit flag that names the path.
- [ ] **R-LG-4 MUST**: canary tests. With debug at maximum, drive pairing, receiving and sending through the fake with a body `CANARY-BODY-…`, a token `CANARY-TOKEN-…` and a QR URL `CANARY-QR-…`. Assert that none of them appears in the captured log output or in any `error.Error()` string that reaches the UI or the logs.
- [ ] **R-LG-5 MUST**: no secret or personal data in `panic` values. Domain types that carry secrets (session blob, QR) implement `String()`/`GoString()`/`Format()` to return `[redacted]`, so an accidental `%v` is safe.

### QR pairing (R-QR) [#5, #7]
- [ ] **R-QR-1 MUST**: the QR URL is never logged, copied to the clipboard, written to disk or shown as text. It is only rendered as an image in the pairing view.
- [ ] **R-QR-2 MUST**: the reference to the QR is dropped on success, cancel, timeout or window close, and the widget is cleared. The refresh loop stops after its attempt budget, and no QR stays on screen after a timeout.

### Consent and network (R-CO, R-TR) [#5, #7]
- [ ] **R-CO-1 MUST**: no socket is opened before the user clicks "Connect" on the pairing screen. That includes `FetchConfig`, `NewClient` side effects and DNS. The consent text says that traffic goes through Google's servers to the phone, and that Google sees metadata (sender/recipient, timing).
- [ ] **R-CO-2 MUST**: on launch with a saved session, auto-connect is allowed (consent was given at pairing). After a logout, consent is asked again.
- [ ] **R-CO-3 MUST**: the app never contacts any host other than what libgm needs: no telemetry, no crash reporting, no update check, no font or CDN fetch, no remote avatar or link-preview fetch. Verified at #10 with a network trace (for example `strace -f -e connect` or Little Snitch), before and after consent.
- [ ] **R-TR-1 MUST**: system CA roots, TLS ≥ 1.2, no `InsecureSkipVerify` and no custom `VerifyPeerCertificate` anywhere. `scripts/check-rules.sh` enforces this in CI, and a staticcheck rule is optional. The `exhttp.ClientSettings` passed to libgm are reviewed in #5.

### Untrusted content rendering (R-IN) [#8]
- [ ] **R-IN-1 MUST**: message bodies, contact names and conversation titles are rendered as **plain text** (`widget.Label`, or `RichText` with `TextSegment` only). Never use `NewRichTextFromMarkdown` or `ParseMarkdown`, and never `canvas.NewImageFromURI` or `storage` with an http(s) URI. Markdown image syntax would fetch remote images: that is a tracking pixel that leaks the user's IP and read time, and it breaks R-CO-3.
- [ ] **R-IN-2 MUST**: links are not clickable in v1. If they are added later, they open in the system browser only after a click and a confirmation that shows the full URL. Nothing is opened automatically.
- [ ] **R-IN-3 SHOULD**: strip or show bidi override and isolate characters (U+202A–202E, U+2066–2069) and other control characters in names and previews, so a name cannot spoof a sender. Cap the rendered body length (for example 64 KiB, with an ellipsis after it) and the per-conversation message count in the store (the page sizes in `config`).
- [ ] **R-IN-4 MUST**: protobuf to domain conversion (`convert.go`) never panics on missing or nil fields. Fuzz it (`go test -fuzz`) with synthetic gmproto messages.
- [ ] **R-IN-5 MUST** [#21]: image bytes from the phone are untrusted and are decoded only in `internal/avatar` (no Fyne), never by Fyne (`NewImageFromReader`, `FromResource` or `FromURI` with avatar data are forbidden) and never through `image.Decode` (the global decoder registry). Limits, in this order, all on the same in-memory byte slice: input ≤ `config.AvatarMaxInputBytes`; magic bytes JPEG or PNG only, then `jpeg.Decode`/`png.Decode` called directly; `DecodeConfig` side ≤ `config.AvatarMaxSide` and pixels ≤ `config.AvatarMaxPixels` before any pixel allocation; the decoded bounds re-checked; decode under `recover`; one decode at a time. Any failure means "no photo". The output is re-encoded (which also strips EXIF and GPS metadata) and must fit `config.AvatarMaxStoredBytes`. The response map from the phone is trusted only for the IDs we asked for: entries for unrequested IDs, and batches over `config.AvatarBatchSize`, are dropped. Never log image bytes, participant IDs or names; count rejections only. Fuzz the whole pipeline (`FuzzProcess`), and test a decompression bomb, a JPEG with a second, larger SOF marker, 16-bit PNG, truncated input, and non-JPEG/PNG formats that claim `.jpg`.

### At rest (R-AR) [#7, #12]
- [ ] **R-AR-1 MUST** (rewritten for A1): message data, contact data and IDs reach the disk **only inside the sealed cache** (`cache.db`, R-CA-*). Fyne `Preferences` may only hold UI layout values (allow-list), and nothing is written to Fyne `Storage`. Temp files exist only for the cache compaction (R-CA-7). A test lists the app's config and cache directories after an integration run and asserts that nothing else exists.
- [ ] **R-AR-2 MUST** (now active, bbolt instead of SQLCipher): the cache master key is 32 bytes from `crypto/rand`, stored in its own keychain entry (`cache-key`). It is never derived from the session, never written to a file and never logged. It is created only after a successful keychain write [#4 CacheKeyStore].

### Encrypted message cache (R-CA) [#12 cache, #13 outbox/sync, #4 CacheKeyStore, #6 wipe order]
- [ ] **R-CA-1 MUST** [#12]: keys are derived with HKDF-SHA256 from the master key, using two distinct `info` labels (`.../cache/v1/enc` and `.../cache/v1/idx`) to produce `kEnc` and `kIdx`. Records are sealed with AES-256-GCM, each with a fresh 96-bit nonce from `crypto/rand`. A nonce is never derived from a counter or an ID.
- [ ] **R-CA-2 MUST** [#12]: the AAD is `"dev.messagesnative.app/cache/v1" ‖ bucket ‖ record key`, with each part length-prefixed so that no two different values concatenate to the same bytes. A test moves a sealed value to another key or bucket and asserts that opening it fails.
- [ ] **R-CA-3 MUST** [#12]: no ID, phone number or name appears in clear in a bucket name or a key: they are HMAC(kIdx, …) only. **Canary test:** cache a conversation and messages containing `CANARY-BODY-…`, a phone number `+15550100…` and an ID `CANARY-ID-…`, then grep the raw bytes of `cache.db` (and of every file in the cache directory, after a compaction too): none of them may appear.
- [ ] **R-CA-4 MUST** [#12]: the directory has mode 0700 and the file mode 0600. At open, `Lstat` the directory and the file: if either is a symlink, is not owned by the user, or has wider permissions, fix the mode if possible, otherwise refuse and fall back to memory mode. bbolt is never opened through a symlink.
- [ ] **R-CA-5 MUST** [#12]: with no keychain (`ErrUnavailable`), use `cache.NewMemory()`. Nothing is written to disk, and a banner says the messages are not saved. A test on the erroring keyring asserts that the cache directory stays empty.
- [ ] **R-CA-6 MUST** [#12, #6]: wipe only when it is meant (this mirrors R-KC-3):
  - **Wipe** (shred the key, delete the cache) on: logout, a fatal auth error, "Clear local cache", pairing a different phone, `ErrNotFound` for the key while the file exists, a key-check failure, an AEAD failure, or a bbolt open or format error.
  - **Never wipe** on `ErrUnavailable` or any other transient keychain error (keyring locked, D-Bus down, the user declined the prompt). In those cases, run in memory mode **for this launch only**, leave `cache.db` untouched and show a banner. Otherwise one locked keyring at login destroys the user's history.
  - **A bbolt open error is not always corruption.** Only a format, checksum or version error (`ErrInvalid`, `ErrChecksum`, `ErrVersionMismatch`) means wipe. The following never wipe: the lock timeout (`ErrTimeout`, another instance holds the file; open with an explicit `Options.Timeout`), permission errors, `ENOSPC` and I/O errors. Those mean memory mode plus a banner.
  - When a single record fails AEAD but the key check passes, delete that record only and let the next sync rebuild it. A key-check failure wipes everything.
  - Log only the error class.
- [ ] **R-CA-7 MUST** [#6, #12]: the wipe order is: shred the key (`CacheKeyStore.Delete`), then `cache.Wipe()`, then `session.Delete()` (when the trigger is logout or fatal auth). If the key delete fails, it is reported and the user is told, never ignored. `Wipe()` removes the **whole cache directory content** (`cache.db`, compaction temp files, lock files), not only `cache.db`. At startup, compaction temp files left behind by a crash are deleted.
- [ ] **R-CA-8 SHOULD** [#12]: bbolt keeps deleted or overwritten values in free pages. Those are still sealed, but the live key can open them, so a message deleted on the phone stays recoverable from the file until the pages are reused. Fix (ADR §11.4): compact after any deletion or eviction, regardless of the 50 % free-page threshold. The compaction runs in the background after the first paint, and a short window before it finishes is accepted. A sealed "compaction pending" flag in `meta` survives quitting the app, so a compaction that is interrupted runs again at the next launch.
- [ ] **R-CA-9 MUST** [#13]: outbox rules:
  - Compose only while paired.
  - Drain only after `Ready` on the session that queued the item. The item stores the hash of the pairing it was queued under, and an item from another pairing is dropped and never sent.
  - Items older than 24 h, or with a queued time in the future (the clock was moved back), become **Failed**: they are never sent automatically and can only be resent by a click.
  - The outbox is wiped together with the cache.
  - "Pairing a different phone" is detected by comparing a sealed HMAC(kIdx, phone device ID) kept in the `meta` bucket. On a mismatch, wipe before writing anything else.
  - The item keeps its tmp ID. After a crash mid-send, the sync looks for that tmp ID among the fetched messages. If it is missing, the item becomes **Failed** and waits for a manual Resend: it is never re-sent automatically (ADR §11.5/11.6).
- [ ] **R-CA-12 MAY** [#12]: pad each plaintext to a multiple of 32 bytes before sealing, so the cache leaks message length less precisely. This is optional, because sizes are part of the accepted leakage.
- [ ] **R-CA-13 SHOULD** [#12]: a corrupt file must never crash the app at every launch. Check lengths before slicing record keys, and recover from a bbolt panic inside the cache layer. Per the architect's ADR §11.6 update, a recovered panic means memory mode for that launch plus a sealed `check` flag. The next Open runs `tx.Check()` and wipes only if the check reports errors. SHOULD: escalate to a wipe after 3 consecutive recovered panics, so a panic the check does not detect cannot silently disable the cache, and offer "Clear local cache" from the memory-mode banner.
- [ ] **R-CA-10 MUST** [#12, amended #21]: only conversation metadata, message text with status and timestamps, the outbox, local pin overrides and contact-photo thumbnails are cached. Thumbnails are our own re-encoded 120 px JPEGs (never the phone's original bytes), in the `avatars` bucket under an HMAC key (kIdx, length-prefixed label "avatar" and the participant ID), sealed like every record, and every record, "no photo" included, is padded to one fixed size (`config.AvatarRecordSize`). The added leakage is the number of avatar records. At most `config.AvatarMaxCached`; every deletion marks a compaction (R-CA-8); wiped with the cache. Never media, group avatars, drafts, the QR code, AuthData or the cache key.
- [ ] **R-CA-11 SHOULD** [README]: the README states the accepted leakage (counts, timestamps, sizes), that swap and hibernation images are out of scope, that file systems and SSDs may keep freed blocks of old cache files (after compaction or wipe), and that full-disk encryption is recommended. On Linux, it also tells users to exclude `~/.cache/messages-native` from backups.

### Process hardening (R-PR) [#2, #6]
- [ ] **R-PR-1 SHOULD**: at startup, set `RLIMIT_CORE` to 0 (Linux and macOS) and `prctl(PR_SET_DUMPABLE, 0)` on Linux. This blocks core dumps holding keys, and blocks same-user ptrace and `/proc/<pid>/mem` reads. It is one small `internal/harden` file per OS with a build tag.
- [ ] **R-PR-2 SHOULD**: after `Save`, overwrite the `[]byte` session blob with zeros (best effort, since Go's GC can copy it). Do not convert secrets to `string` more than libgm forces.
- [ ] **R-PR-3 MUST** [#6] (raised from SHOULD after A1): run as a single instance. Without the lock, two instances can each run `CacheKeyStore.LoadOrCreate` at the same time. The second key overwrites the first, so the first instance seals records under a key that is gone, and the next launch has to wipe. Take a lock in `$XDG_RUNTIME_DIR` (Linux) or `$TMPDIR` (macOS) with mode 0600 and no content. Two clients refreshing the same AuthData race each other and can get the device unpaired.
- [ ] **R-PR-4 MUST**: the app runs as an unprivileged user process: no setuid, no daemon, no listening socket, no secrets in argv or env.

### Supply chain and repository (R-SC) [#2, CI]
- [ ] **R-SC-1 MUST**: libgm is pinned to an exact tag or pseudo-version, and `go.sum` is committed. Builds use `-mod=readonly` and the default `GOPROXY`/`GOSUMDB` (never `GONOSUMDB`/`GOFLAGS=-insecure`). Every libgm upgrade needs a security review of the diff in `pkg/libgm/crypto`, `pair*.go`, `longpoll.go` and logging calls.
- [ ] **R-SC-2 MUST**: `govulncheck ./...` runs in CI and before every release, and a finding that is reachable blocks the merge.
- [ ] **R-SC-3 SHOULD**: release builds use `-trimpath` (so the developer's home path is not embedded) and `-ldflags=-s -w`.
- [ ] **R-SC-4 MUST**: `gitleaks` runs in CI and as an optional pre-commit hook. `.gitignore` covers `.env`, `*.pem`, captured fixtures (`testdata/captures/`) and any `*.authdata*`. Fixtures follow the scrubbing rule in ADR §10.2.

## 5. Findings for the Architect (decisions or ADR updates needed)

| ID | Severity × likelihood | Finding | Proposed narrowest fix |
|---|---|---|---|
| F1 | Medium × Medium | **ACCEPTED for v1** (ADR §3.8, within T8: same-user code execution is out of scope; confirmed in the source of go-keyring v0.2.8, keyring_darwin.go uses `/usr/bin/security`). **macOS: go-keyring writes through `/usr/bin/security`**, so the item's ACL trusts the `security` tool and not our app. Any same-user process can then run `security find-generic-password -s dev.messagesnative.app -w` and probably read AuthData **without a prompt**. To verify on a Mac. On Linux, Secret Service has the same property for an unlocked collection, so this is consistent with T8 being out of scope. | v1: accept it and document it as a known limitation in the README. When packaging (.app, signed): replace the darwin backend of `SecretStore` with the Security framework (cgo is already required by Fyne), so the ACL is bound to the signed binary. Only `internal/session` changes. |
| F2 | Medium × Medium | The keychain size limit on macOS is probably not only a Windows problem (R-KC-7). | Add a round-trip test of `Save` with a real-size blob on macOS in #4. Compress the blob if needed. |
| F3 | Medium × Medium | Rendering Markdown or URIs in Fyne would fetch remote content that a sender controls (R-IN-1). The ADR does not forbid it. | Add one line to ADR §8 and a grep rule in CI. |
| F4 | Medium × Medium | ADR §7 shows logout as `Unpair -> Delete`. If `Unpair` fails, the local secret could survive (R-KC-5). The deletion rules on keyring errors are also not specified (R-KC-3). | Clarify ADR §7 as "Unpair best-effort, then always Delete + Clear", and add the delete matrix from R-KC-3. |
| F5 | Low × Medium | There is no single-instance guard (R-PR-3), and no core-dump or ptrace hardening (R-PR-1). | Small additions to #2 or #6. |
| F7 | **Medium × Medium** | ADR §11.6 says "key missing but file present: shred and wipe". If a launch with a locked or unavailable keyring is read as "key missing", the user's whole cache is destroyed. | ADR §11.6: wipe only on `ErrNotFound`. `ErrUnavailable` means memory mode for this launch and the file is left untouched (R-CA-6). |
| F8 | Low × Medium | bbolt free pages keep old ciphertext that the live key can still open, so a message deleted on the phone can be recovered until the pages are reused. | Compact at the next startup after any deletion (R-CA-8). |
| F9 | Low × Low | `Wipe()` as described closes and deletes `cache.db` only. A compaction temp file left behind by a crash would survive a logout. | `Wipe()` empties the cache directory, and startup removes leftover temp files (R-CA-7). Outbox items are bound to the pairing they were queued under (R-CA-9). |
| F10 | **Medium × Medium** | ADR §11.6 says "bbolt open error means wipe". bbolt also returns an error on a lock timeout (a second instance is running), on EACCES, on ENOSPC and on I/O errors. Read literally, starting the app twice, or a full disk, destroys the cache. | Wipe only on `ErrInvalid`, `ErrChecksum` or `ErrVersionMismatch`. Use memory mode for anything else. Delete only the failing record when a single record fails AEAD (R-CA-6). |
| F11 | Low × Low | In the Flatpak, `--talk-name=org.freedesktop.secrets` gives the app the whole Secret Service: every item of the unlocked collection, not just its own. go-keyring has no Secret portal backend. | Accept for v1 and document it (manifest comment, docs/release.md). Later: a SecretStore backend on `org.freedesktop.portal.Secret` (only `internal/session` changes, like F1). |
| F12 | Medium × Low | `workflow_dispatch` from any branch reaches the `release-macos` environment, so modified code on that branch could take the signing keys. | Give the environment only on tag runs, restrict the environment to `v*.*.*` tags with a required reviewer, and protect `v*` with a tag ruleset (review of #17, S1). |
| F6 | Low × Low | Fyne `Preferences` and `Storage` are an easy way to put data on disk by accident (R-AR-1). | Allow-list the preference keys and add the test in R-AR-1. |

## 6. How #10 will check it

For each requirement, #10 does a code review, runs the canary log test (R-LG-4) and a network trace before and after consent (R-CO-1/3), lists the files left on disk after a run (R-AR-1), runs the cache canary scan on `cache.db` and its directory (R-CA-3), runs the wipe-order and locked-keyring tests (R-CA-6/7), runs the CI grep rules (`InsecureSkipVerify`, `MockInit`, `FromMarkdown`, `ImageFromURI`), `govulncheck` and `gitleaks`, and on a Mac runs the keychain checks F1/F2. Before the first `v*` tag, it confirms that `ui.Run` wires the real Controller and not `ui/preview` (the fake backend, a temporary stand-in until #9 switches main to `ui.RunWith(controller)`). On Linux, it locks GNOME Keyring and declines the prompt, and locks the KeePassXC database, then asserts that `SecretStore`/`CacheKeyStore` return `ErrUnavailable`, never `ErrNotFound`. go-keyring falls back from the `login` collection to the `default` alias, so a changed default collection can look like a missing entry (review of #4, N1).
