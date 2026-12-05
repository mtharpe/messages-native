# Messages Native — Architecture (ADR-001)

Status: **Accepted** (2026-11-28) · Amended A1 (2026-11-28): product context and
encrypted offline cache · Owner: Architect

## 0. Product context (from the user)

- **What it is:** a desktop client that works and looks like standard Google
  Messages (Messages for Web): a two-pane layout, conversation list on the left,
  thread on the right, chat bubbles, a composer at the bottom.
- **Why it exists:** it is native, not Electron. The main advantage is **much lower
  memory use** than a browser tab or an Electron wrapper. Memory is a
  first-class requirement (budget in §11.7: ≤ 150 MB PSS under load, ≤ 140 MB
  after 10 minutes idle).
- **Memory trade-off (user, 2026-11-30, #25):** colour emoji stay and Fyne stays
  stock. That fixes the idle target at 140 MB; the old 120 MB is kept only as a
  stretch goal that needs a Fyne patch (§11.7).
- **Hard constraint:** it **caches messages** for speed (instant start, no wait
  for the phone) and for **offline use** (read and compose without the phone or
  the network). The cache is encrypted at rest (§11).
- **Look, not branding:** we follow the layout and interaction patterns. We do
  not use Google's logo, the product name "Google Messages" as the app name,
  or Google's proprietary fonts or icons. The app is called "Messages Native".

## 1. Decision

A single native Go binary for Linux and macOS:

- **Protocol:** `libgm` (`go.mau.fi/mautrix-gmessages/pkg/libgm`), the open-source
  implementation of the Google Messages for Web pairing protocol. The user pairs
  through their Google account (cookies pasted in the app, then an emoji
  matched on the phone, §14); QR pairing is no longer offered by the phone. The
  phone stays the SMS/RCS endpoint and the desktop app is a paired client.
- **UI:** Fyne v2 (`fyne.io/fyne/v2`), compiled to native code, no Electron, no
  webview, no HTML.
- **Secrets:** the libgm session (`AuthData`: pairing keys and tokens) is kept
  only in the OS keychain through `github.com/zalando/go-keyring`
  (Secret Service over D-Bus on Linux, Keychain on macOS). No password ever
  exists in the app.
- **Message data:** an **encrypted on-disk cache** (bbolt, one AES-256-GCM
  sealed record per item, key in the OS keychain), plus a small in-RAM window
  over it. See §11. Without a keychain, nothing is written to disk and the cache
  lives in memory for that run only.
- **Run contract:** `make run` (wrapper around `go run ./cmd/messages-native`).

## 2. Why

| Option | Verdict |
|---|---|
| libgm web pairing (chosen) | The only maintained, working implementation of the protocol. Lets v1 really send and receive. |
| Writing our own port of the protocol (Rust, etc.) | Avoids AGPL, but means weeks of reverse-engineering and carries the same ToS risk. Rejected. |
| Official API | Does not exist for consumer Google Messages. |
| Fyne (chosen) | Pure Go on top of libgm, same language end to end. Builds with one command on both OSes. |
| GTK4 / libadwaita | Best look on Linux, poor fit on macOS (Homebrew GTK). Rejected for v1. |
| Qt 6 via miqt | Native look, but a heavy cgo build and Qt has to be installed. Rejected for v1. |
| Tauri / Wails | Webview-based, so it conflicts with "no web technologies". Rejected. |

## 3. Consequences (what this breaks or costs)

1. **Licence:** libgm is AGPL-3.0, so this repository must be AGPL-3.0
   (`LICENSE` file, and the source must be offered to anyone who gets a binary).
2. **Unofficial protocol:** Google can change it without notice. Pin the libgm
   version in `go.mod` and keep everything libgm-specific inside
   `internal/gmclient` so a breakage touches one package.
3. **Phone dependency:** the phone must be online. When it is not, the app shows
   "Phone not reachable"; it is not treated as a crash.
4. **Data path through Google:** traffic goes app ⇄ Google relay
   (`instantmessaging-pa.googleapis.com`) ⇄ phone. Transport is TLS, and payloads
   are additionally AES-CTR + HMAC encrypted with the pairing keys. The user is
   told this on the pairing screen **before** anything is sent (consent rule).
5. **Build prerequisites (Fyne uses cgo + OpenGL):** Go **1.27.4** (pinned in `.go-version`;
   libgm v0.2611.0 needs ≥ 1.26) and a C compiler
   on both OSes; on Linux also the GL/X11 headers (Fedora: `mesa-libGL-devel
   libXcursor-devel libXrandr-devel libXinerama-devel libXi-devel libXxf86vm-devel`;
   Debian/Ubuntu: `libgl1-mesa-dev xorg-dev`); on macOS, the Xcode Command Line
   Tools. The README lists them.
6. **Linux without a Secret Service daemon:** fail closed. The session is not
   persisted, so the user re-pairs on every launch, and a banner explains why.
   Never fall back to a plaintext file.
7. **Look:** Fyne draws its own widgets. We use a custom Fyne theme that gives a
   Google-Messages-like look (§0) instead of a platform-native look. That is
   accepted for v1.
8. **macOS Keychain ACL (accepted limitation, security F1):** go-keyring writes
   through `/usr/bin/security`, so the item's ACL trusts that tool and not our
   app. Any process running as the same user can likely read the session without
   a prompt, which is the same as Linux Secret Service. Code running as the same
   user is out of the v1 threat model. When the app is signed and packaged, the
   darwin `SecretStore` moves to the Security framework (cgo); only
   `internal/session` changes.
9. **Keychain size limit (security F2):** macOS go-keyring rejects large items
   (`ErrSetDataTooBig`, roughly 4 KB once encoded). `SecretStore` stores
   `base64(zlib(AuthData))`. #4 round-trips a real-size blob on a Mac. If that
   still does not fit, the pre-approved fallback is **envelope encryption**: a
   random 256-bit key lives in the keychain, and AuthData is sealed with
   AES-256-GCM in a 0600 file under the user config directory. The keychain
   stays mandatory (no keychain means no persistence, R-KC-2), so this is not a
   "file fallback". It is applied on every platform, so there is one code path.
   **Amended 2026-12-05 (#41).** The stored-value cap is per platform
   (`internal/session/cap_*.go`): **Linux 16,384 characters** (the Secret
   Service carries the value over D-Bus, with no small limit; about 5× the
   worst measured Gaia session, and it still catches a runaway jar), and
   **darwin 2,900** while it writes through `/usr/bin/security`. A Gaia
   session with a 1 KB Tachyon token and a rotated 10-cookie jar stores about
   3,100 characters, so on darwin it does not fit. The signed macOS release
   must either move darwin to the Security framework (point 8, F1) with a
   re-measured margin of at least 10 %, or turn on envelope encryption
   (R-KC-8). Envelope encryption stays pre-approved and off. Over the cap,
   `Save` fails with `ErrTooLarge`: memory-only for the run, with the R-KC-4
   banner. This drops the old "enforced on every OS, so Linux CI catches a Mac
   problem" property; the darwin-tagged size test on macOS CI replaces it.

## 4. v1 scope

In scope:
- Google-account (Gaia) pairing with pasted cookies and the emoji match (§14).
  On launch the app starts paused on the cache, and "Use here" connects with
  the keychain session (§15.3).
- Conversation list, sorted by last activity, shown **from the cache at launch**
  and then refreshed from the phone.
- Thread view: paged from the cache (scrolling up loads older pages), plus new
  messages arriving live.
- Sending a text message in an existing conversation, **including offline**: it
  goes into the outbox and is sent on reconnect (§11.5).
- Google-Messages-like theme: contact photos from the phone with initials as the
  fallback (§13; never fetched from a URL),
  bubbles, light and dark modes that follow the system.
- Connection status bar (Connecting / Connected / Offline, showing saved messages /
  Phone not reachable / Error).
- Logout = unpair on the server + shred the cache + delete the keychain entries +
  clear memory. A "Clear local cache" menu item shreds only the cache.

Out of scope for v1: media/attachments (not cached either), new conversation,
groups management, reactions, search, desktop notifications, packaging
(.app / Flatpak). (Google-account pairing moved into v1 on 2026-11-30, §14.)

## 5. Module layout

```
cmd/messages-native/main.go     wiring only: build deps, start app, run UI
internal/config/                constants: app ID, keychain service/key names, page sizes
internal/domain/                Conversation, Message, Participant, ConnState, Event types
                                + `Messenger` interface (the port the app depends on)
internal/gmclient/              ONLY package importing libgm; implements domain.Messenger
  client.go                     lifecycle: New, Pair, Connect, Disconnect, Unpair
  events.go                     libgm events -> domain.Event
  convert.go                    gmproto -> domain types
  send.go                       SendText (builds SendMessageRequest, tmp ID)
internal/fake/                  in-memory domain.Messenger for UI work and tests
internal/session/               SecretStore (session blob) + CacheKeyStore (cache key), keyring impl
internal/cache/                 encrypted on-disk cache (§11): Store interface,
  bolt.go                       bbolt open/close, buckets, schema version
  seal.go                       HKDF key split, AES-GCM seal/open, HMAC index keys
  conversations.go, messages.go upserts and pages
  outbox.go                     queued outgoing messages
  evict.go                      size caps, eviction, compaction
  memory.go                     in-memory Store (no keychain, tests)
internal/store/                 small in-RAM window over the cache (list + open threads), mutex-guarded
internal/app/                   Controller: connection state machine, event -> cache -> store -> UI
internal/app/view/              UI-facing contract, no Fyne: Backend interface, Status, Banner,
                                Change, ThreadWindow (the Controller implements view.Backend)
internal/ui/                    window.go, pairing.go, conversations.go, thread.go,
                                composer.go, statusbar.go
```

Rules: `ui` imports `app/view` and `domain`, never `gmclient`, `app` internals or libgm. `app` imports
`domain`, `store`, `cache` and `session`, never libgm. `cache` imports only
`domain` (+ bbolt, x/crypto); it gets its key as bytes and never calls the keychain. Each file has one responsibility
(AGENTS.md).

## 6. Key contracts

```go
// internal/domain
type Messenger interface {
    StartPairing(ctx context.Context) (<-chan PairingUpdate, error) // QR URLs, refreshed; then success/failure
    Connect(ctx context.Context) error                               // uses restored session
    UseHere(ctx context.Context) error                               // reclaim the single active web session
    ListConversations(ctx context.Context, limit int) ([]Conversation, error)
    FetchMessages(ctx context.Context, convID string, before *MessageRef, limit int) ([]Message, error) // nil = newest page
    SendText(ctx context.Context, convID, tmpID, text string) error  // caller-supplied tmpID from NewTmpID()
    Events() <-chan Event                                            // MessageReceived, MessageStatus, ConversationUpdated, ConnStateChanged, SessionChanged, MessageDeleted{ConvID, MessageID}
    SessionBlob() (SessionData, error)                               // AuthData; a []byte type that prints [redacted] (R-LG-5)
    PairedPhoneID() (string, error)                                  // stable non-secret phone ID; ErrNotPaired without a session
    Unpair(ctx context.Context) error
    Close() error
}

// internal/session
type SecretStore interface {
    Load() (domain.SessionData, error)   // ErrNotFound when unpaired; SessionData prints [redacted]
    Save(blob domain.SessionData) error
    Delete() error
}
type CacheKeyStore interface {     // keychain entry "cache-key", separate from the session
    Load() (CacheKey, error)         // ErrNotFound + existing file = preserve file, memory mode (§11.6)
    LoadOrCreate() (CacheKey, error) // CacheKey is a []byte type that prints [redacted]; creates 32 random bytes ONLY on ErrNotFound, after a successful keychain write
    Delete() error                 // crypto-shred
}
// session errors: ErrNotFound, ErrUnavailable (transient: never wipe), ErrCorrupt (R-KC-6), ErrTooLarge (R-KC-7)

// internal/cache
type Store interface {
    UpsertConversations(convs []domain.Conversation) error
    Conversations(limit int) ([]domain.Conversation, error)            // by last activity
    UpsertMessages(convID string, msgs []domain.Message) error         // by message ID
    Messages(convID string, before *domain.MessageRef, limit int) ([]domain.Message, error) // one page, newest first; nil = newest
    ReplaceTmpID(convID, tmpID, realID string) error
    DeleteMessage(convID, msgID string) error
    EnqueueOutbox(item domain.OutboxItem) error   // same ID replaces in place (keeps FIFO position)
    Outbox() ([]domain.OutboxItem, error)
    RemoveOutbox(id string) error
    BindPhone(phoneDeviceID string) error  // first call stores sealed HMAC; different phone -> ErrPhoneChanged
    Maintain() error                       // eviction + compaction; called in background after first paint
    Wipe() error  // drop all data and delete the file (the caller shreds the key FIRST)
    Close() error
}
// package funcs: Open(dir, key), NewMemory(), DefaultDir(), Exists(dir), WipeDir(dir)
// errors: ErrCorrupt (preserve file, memory mode), ErrCacheUnavailable (memory mode, file untouched), ErrPhoneChanged, ErrClosed
```

Startup sequence (the Controller, #6):
1. `cacheKeys.Load()`.
   - `ErrUnavailable`: use `NewMemory()` with a banner, and leave the file untouched.
   - `ErrNotFound` and `Exists(dir)`: run `WipeDir`, then `LoadOrCreate`.
   - `ErrNotFound` alone: `LoadOrCreate`.
   - The key's own `ErrCorrupt`: `Delete`, then `WipeDir`, then `LoadOrCreate`.
2. `Open(dir, key)`.
   - `ErrCorrupt`: `cacheKeys.Delete`, then `WipeDir`, then `LoadOrCreate`, then `Open`.
   - `ErrCacheUnavailable`: use `NewMemory()` with a banner.
3. `BindPhone(messenger.PairedPhoneID())` after the pairing succeeds and after
   every Connect. `OutboxItem.PairingHash` = `PairedPhoneID()` as is. The phone ID
   is `hex(SHA-256("dev.messagesnative.app/phone-id/v1\0" ‖ AuthData.Mobile.SourceID))[:32]`:
   128 bits, set once at pairing, unchanged by token refreshes, and holding no raw
   personal data (with Google-account pairing, SourceID can be an e-mail address).
   A paired session with no SourceID returns `ErrSessionCorrupt`.
   - `ErrPhoneChanged`: shred, wipe and reopen.


**UI contract (`internal/app/view`, decided 2026-11-28):**
- **Snapshots:** `Status()`, `Conversations()`, `Thread(convID) ThreadWindow`. They
  return copies and never block on the network.
- **`Subscribe(Listener) (unsubscribe func())`:** delivers `Change{Kind, ConvID}`
  from any goroutine and never blocks. The UI wraps each change in `fyne.Do` and
  re-reads the snapshots.
- **Actions** (fire and forget): `StartPairing(ctx)`, called only from the
  consent screen's Connect button, plus `UseHere`, `OpenConversation`,
  `LoadOlder`, `LoadNewer`, `Send`, `Resend`, `DeleteFailed`, `Logout`,
  `ClearCache` and `Reconnect` (Try again on StateError; resets the backoff).
  Snapshot `PendingOutbox() int` (Queued, Failed and Unconfirmed items) feeds the Log out and
  Clear cache confirmations.
- **Signed-out notice:** after a fatal auth error the Controller goes to
  `Unpaired` with `Cause == CauseAuth` and keeps that cause until the user clicks
  Connect. An explicit Logout ends in `Unpaired` with `CauseNone`, so it shows no
  notice. `BannerUnpairFailed` is cleared on the next successful pairing.
- **`Status{State domain.ConnState; Cause domain.ConnCause; Paired; Banners}`.**
  Banners: SessionNotSaved, SessionSaveFailed, CacheMemoryOnly, UnpairFailed
  (R-KC-5: remove the device on the phone) and CacheKeyDeleteFailed (R-CA-7).
  The UI shows "Offline, showing saved messages" when `Cause == CauseNetwork`
  and the state is neither Ready nor Unpaired. gmclient sets `Cause` from the
  libgm error class.
- **No error text:** Status carries no error string. The UI shows one generic
  message per state (R-LG-2).
- **Window choice:** pairing screen iff `!Paired`, otherwise the list. The
  Controller loads the session and opens the cache synchronously in
  `Start()`, before `ui.RunWith(backend)`, so `Paired` and the cached list are
  ready on the UI's first read.

`domain.Message.Status` gains `Queued`. `domain.OutboxItem` = {ID, ConvID, TmpID,
Text, CreatedAt, Attempts, PairingHash}. `domain.MessageRef` = {ID, Timestamp}:
libgm's paging cursor needs both, and the cache has both. `domain.NewTmpID()`
produces libgm's format (a random lowercase v4 UUID, as `util.GenerateTmpID` does in v0.2611.0) without importing libgm.
gmclient rejects any other format with `ErrInvalidArgument`. The tmp ID is
written to the outbox BEFORE the send, so after a crash the reconnect sync can
look for it (§11.5).

`ConnState` values: `Unpaired`, `Pairing`, `Connecting`, `Ready`, `Reconnecting`
(transient listen error), `PhoneOffline` (phone not responding), `ActiveElsewhere`
(another Messages for Web tab took the session; the UI offers "Use here", which
calls `UseHere`), `Error`. A fatal error, or the pairing being revoked from the
phone, maps to `Unpaired`.

`SessionChanged` is emitted on pairing success and on every libgm token refresh.
On it, the app calls `SessionBlob()` and re-saves the keychain entry. gmclient
never touches the keychain, and no libgm or gmproto type ever leaves gmclient.

The exact libgm API is verified at v0.2611.0 (2026-11-16) in `docs/protocol-findings.md` §2. Key
points: the libgm event handler is synchronous and must not block, so gmclient
copies events onto a buffered channel. `SendText` resolves the participant ID and
the SIM payload internally from `Settings` and `Conversation` events. `IsOld`
messages are replays: they update the store and are never notified as new.

## 7. Runtime flow

```
launch -> open cache (key from keychain) -> render cached list immediately
       -> session.Load
  ├─ not found ──> Unpaired: pairing screen (consent text + "Connect" button)
  │                 -> StartPairing -> QR shown (refreshes) -> PairSuccessful
  │                 -> SessionChanged -> session.Save(SessionBlob)
  │                 -> Disconnect, wait ≥ 2 s (or the phone unpairs us) -> Connecting
  └─ found ──────> Paused{StartedPaused} (cache only; §15.3)
                    -> "Use here" -> Connecting -> Connect -> Ready
Ready: ListConversations -> cache upsert -> store window -> list view
       select conv -> cache page shown at once -> FetchMessages -> merge -> refresh
       Events(): MessageReceived/Status -> cache upsert -> store window -> UI refresh
       drain outbox (§11.5)
       send -> optimistic message (status Sending) -> SendText -> status from events
not Ready: reading is from the cache; send -> outbox (status Queued)
fatal auth error -> cacheKey.Delete -> cache.Wipe -> session.Delete -> Unpaired
logout -> Unpair (best effort, 5 s timeout) -> ALWAYS cacheKey.Delete -> cache.Wipe
          -> session.Delete -> store.Clear -> Unpaired
          (if Unpair failed: tell the user to remove the device on the phone)
```

Delete matrix: `session.Delete()` is called ONLY on (a) explicit logout,
(b) a fatal auth error (`ListenFatalError` with keys rejected or permission denied,
`RevokePairData`, `GaiaLoggedOut`), or (c) a keychain blob that cannot be parsed.
`ErrUnavailable` or any transient keyring error never deletes and never starts
pairing silently. A failed re-save after `SessionChanged` shows a banner.
A single-instance lock (one running client per user) prevents two clients from
refreshing the same AuthData.

Threading: libgm calls back on its own goroutines. The Controller is the only
writer to `store` (mutex-guarded). Every UI change goes through `fyne.Do`
(Fyne ≥ 2.6); no widget is touched from a libgm goroutine.

## 8. Security rules (mapped to AGENTS.md)

- **No password stored:** the app has no password field at all. Auth is Gaia
  pairing (§14): the user pastes Google session cookies, never a password. Those
  cookies are account-wide credentials and follow the R-GA rules.
- **Tokens:** stored only in the OS keychain, written with the service
  `dev.messagesnative.app` (constant in `config`). They are never put in
  logs, env, files or crash output.
- **At rest:** message data reaches the disk **only** inside the encrypted cache
  file (§11). It is never in logs, Fyne Preferences, temp files or anywhere else.
  Debug logging (zerolog) is off by default, and even when enabled it redacts
  message text and participant identifiers.
- **In transit:** TLS to Google plus libgm's payload encryption; certificate
  validation is never disabled.
- **Untrusted content (security F3):** message bodies, contact names and titles
  are rendered as plain text only (`widget.Label` / `TextSegment`). No
  `NewRichTextFromMarkdown`, no `ParseMarkdown`, no `NewImageFromURI` or http(s)
  `storage` URIs, so nothing remote is ever fetched (no tracking pixels). Links
  are not clickable in v1. CI enforces this with a grep rule.
- **QR URL = key material:** it embeds the AES/HMAC keys. It is never logged, it is
  held only by the pairing screen, and it is dropped on success, cancel or timeout.
- **AuthData** holds an ECDSA private key and tokens. Never put it in error
  strings or `%v` output.
- **libgm logging:** pass `zerolog.Nop()` by default. Even in debug mode, cap
  libgm at Info, because at Debug it logs decrypted payloads.
- **Consent:** nothing is sent before the user clicks "Connect" on a screen that
  states that traffic goes through Google's servers to their phone. No telemetry,
  no crash reporting, no update check.
- **OS policies:** unprivileged user process, no daemon, no setuid; keychain
  access prompts are left to the OS.

## 9. Delivery steps

Tracked as backlog tickets under the epic "v1 native Google Messages client":

1. Scaffold: Go module, Makefile (`make run`), README run contract + prerequisites, AGPL LICENSE.
2. Domain types + `Messenger` port + fake backend.
3. Keychain session store.
4. gmclient adapter over libgm.
5. App controller (state machine) + in-memory store.
5a. Encrypted message cache (§11), between steps 3 and 5.
5b. Offline outbox and sync after reconnect (§11.5).
5c. Google-Messages-like theme and avatars.
5d. Memory and cold-start budget measurements (§11.7).
6. UI: window, pairing screen, status bar.
7. UI: conversation list, thread view, composer.
8. Logout, error and offline states.
9. Security review against section 8.

Steps 6–7 can be built against the fake backend in parallel with step 4.

Detailed requirements with IDs (R-KC, LG, QR, CO, TR, IN, AR, PR, SC) are in
`docs/security.md`. Its MUST items are acceptance criteria on the owning tickets.

## 10. Testing decisions (2026-11-28, answers to QA, see `docs/test-strategy.md`)

1. **Messenger contract suite:** `internal/messengertest` exposes
   `Run(t, newMessenger func(t) domain.Messenger)`. It is delivered with step 2,
   and `internal/fake` must pass it. `gmclient` runs it only as an opt-in
   integration test (build tag `integration` plus env `GM_LIVE=1`, using a real
   throwaway phone). The live run must pass `messengertest.Live()` and
   `SendTo(GM_LIVE_CONV_ID)`, or the send tests are skipped. It never runs in CI.
2. **libgm fixtures:** prefer synthetic `gmproto` messages built in Go test code.
   Captures from a throwaway account are allowed only when a synthetic one cannot
   reproduce a case. Before commit they are scrubbed of phone numbers, names,
   message text and keys, and QA reviews the scrubbing. The owner is whoever holds
   step 4.
3. **CI:** at this 2026-11-28 decision point, there was no git remote and the CI
   host was still open; a GitHub Actions workflow for Ubuntu and macOS (xvfb for
   UI smoke tests) was drafted. The user later chose GitHub Actions, the GitHub
   remote was added, and CI became active. CI and non-publishing tagless artifact
   validation passed on `d400b20` (#15, #17, #36). Real-phone and physical-Mac
   production gates remain separate.
4. **Notifications:** out of scope for v1, so there is no abstraction now. When
   they are added, they go behind a `Notifier` port in `domain`, with a fake.
5. **Platforms:** Linux amd64 (arm64 best effort); **macOS ≥ 13**, both arm64 and
   amd64. Decided 2026-11-28: Go 1.27 needs macOS 13, Apple stopped supporting
   macOS 12 in 2024, and keeping 12 would mean a second release toolchain
   (Go 1.26.x). One Go version, 1.27.4, is used everywhere.
6. **Race checks:** `make test` runs `go test -race ./...`.

## 11. Encrypted offline message cache (amendment A1)

### 11.1 Engine: bbolt with one sealed record per item

| Option | Verdict |
|---|---|
| **bbolt (`go.etcd.io/bbolt`) + per-record AES-256-GCM (chosen)** | Pure Go: no new cgo or system library, so `make run` is unchanged. It is maintained by etcd. Its memory-mapped pages are file-backed and the OS can reclaim them, which keeps the low-memory goal. Range scans by key give paging for free. |
| SQLCipher | Encrypts the whole file, but the maintained Go bindings need OpenSSL (or a stale fork), which means a new system dependency on macOS. Rejected. |
| SQLite (pure Go, modernc) + column encryption | Indexed columns stay in clear text, it adds about 10 MB to the binary, and its page cache costs RAM. Rejected. |
| One encrypted JSON file per conversation | It has to be rewritten on every message and cannot load a single page. Rejected. |

### 11.2 Keys

- The master key is 32 random bytes in the keychain, in the entry `cache-key`
  (service `dev.messagesnative.app`), separate from the session entry. It is
  created only after a successful keychain write.
- HKDF-SHA256 splits it into `kEnc` (AES-256-GCM) and `kIdx` (HMAC-SHA256 for
  record keys), with the distinct info labels `…/cache/v1/enc` and `…/cache/v1/idx`.
- Each record gets a fresh random 96-bit nonce. The AAD is
  `"dev.messagesnative.app/cache/v1" ‖ bucket ‖ record key`, with each part
  length-prefixed, so a record cannot be moved or swapped.
- The cache directory and the file are checked with `Lstat`. The app refuses a
  symlink, a wrong owner or a wrong mode.
- Detailed requirements: `docs/security.md` R-CA-1 to R-CA-11.
- A `meta` bucket holds the schema version and a sealed key-check value.
- **No keychain** (ErrUnavailable): `cache.NewMemory()`. Nothing is written to
  disk, and a banner says the messages are not saved.

### 11.3 Layout

| Bucket | Key | Value (sealed) |
|---|---|---|
| `meta` | `schema`, `keycheck` | version, AEAD(constant) |
| `convs` | HMAC(kIdx, convID)[:16] | Conversation (name, participants, snippet, last activity, unread) |
| `m/<convKey>` | big-endian ms timestamp ‖ HMAC(kIdx, msgID)[:8] | Message |
| `midx` | HMAC(kIdx, msgID)[:16] | key in `m/…` (for status updates and tmp ID replacement) |
| `outbox` | big-endian sequence number | OutboxItem |
| `avatars` | HMAC(kIdx, "avatar" ‖ participantID)[:16] | contact thumbnail, fixed size (§13.4) |

**Accepted leakage:** an attacker with the file but not the key learns the
number of conversations and messages, their timestamps and the approximate
sizes, but no IDs, names, numbers or text.

- **File:** `os.UserCacheDir()/messages-native/cache.db`, in a 0700 directory,
  with the file at 0600.
- **macOS:** `~/Library/Caches` is excluded from Time Machine.
- **Linux:** the README tells users to exclude `~/.cache` from their backups.
- bbolt's file lock stops a second process from opening the cache. The
  single-instance lock (§7) still applies.

### 11.4 Scope and size limits (constants in `internal/config`)

- **Cached:** conversation metadata and the text of messages, with status and
  timestamps, plus the outbox.
- **Cached, padded and capped:** contact photo thumbnails (§13.4).
- **Not cached:** media, drafts, typing state, the
  QR code, AuthData.
- **Caps:**
  - the 200 most recent conversations;
  - the newest 2,000 messages per conversation;
  - a soft cap of 128 MB on the file.
- **Eviction:** at startup and every 500 writes, drop the oldest messages of the
  least recently active conversations until the cache is under the caps.
- **Compaction:** into a temp file in the same directory, then fsync, then
  rename. It runs when more than half the file is free pages, **and also after
  any deletion** (a message deleted on the phone, or eviction), because bbolt free
  pages still hold old ciphertext that the live key can open (security F8). It
  runs in the background **after** the first paint, so the ≤ 1 s cold-start
  target holds.
  A sealed "compaction pending" flag in `meta` makes the next launch retry a
  compaction that was interrupted by a quit or a crash (R-CA-8).
- **Deleted messages:** a message the phone reports as deleted is removed from the
  cache. Any other message stays until eviction (known v1 limitation).

### 11.5 Offline behaviour

- **Read:** the list and the threads open from the cache with no network. The
  status bar shows "Offline, showing saved messages", or "Phone not reachable".
- **Compose:** allowed whenever the app is paired (consent was given at pairing,
  R-CO-2).
  - The message goes into the outbox, sealed, and shows with the status
    **Queued**.
  - On `Ready`, the outbox drains in FIFO order per conversation through
    `SendText`, and each item is removed once the send is confirmed.
  - The outbox survives quitting the app.
  - Each item stores a hash of the pairing it was queued under. Items from another
    pairing are dropped (security F9).
  - An item whose queued time is in the future (the clock moved back) becomes
    Failed, the same as an item older than 24 h.
  - Each item keeps its tmp ID, which prevents double sends. When an item has
    `Attempts > 0` and no outcome is known (the app crashed mid-send), the
    reconnect sync first looks for that tmp ID among the fetched messages. If it
    is there, the item is done. If it is not, the item becomes **Unconfirmed**
    (`domain.StatusUnconfirmed`). It behaves like Failed (Resend / Delete, never
    sent automatically), but the UI says it "may already have been sent, check
    your phone", and Resend asks for a confirmation first. **Failed** is kept for
    messages that were definitely not sent (refused by the phone, or stale).
  - An item older than **24 h** is never sent automatically. It turns **Failed**
    with the actions Resend and Delete, so a stale message is never sent by
    surprise.
- **Sync on reconnect:**
  - upsert `ListConversations(25)`;
  - re-fetch the open thread (`FetchMessages(50)`) and merge by message ID;
  - then prefetch the last 50 messages of the 10 most recent conversations, one
    at a time, at low priority;
  - `IsOld` replays are upserted silently.

### 11.6 Wipe and corruption

- **Logout and fatal auth error:** shred the key first (`CacheKeyStore.Delete`),
  then `cache.Wipe()` (close and delete the file), then `session.Delete()`, in
  that order and always (§7). If the key delete fails, it is reported, never
  ignored.
- **"Clear local cache":** shreds the key and wipes the cache, and keeps the
  session. The next sync rebuilds the cache.
- **Ambiguous key-check or bbolt corruption:** a restored pre-M2 file under
  a different bound key can look corrupt. Preserve the encrypted file and
  queued outbox, use memory mode and require explicit purge or a verified
  migration before replacing it. A missing key with no file can be recreated.
- **Missing cache key with an existing file:** pre-M2 caches used an unbound
  keychain account, so `ErrNotFound` does not prove the file is disposable.
  Preserve the file and queued outbox through pairing and automatic auth
  failures, run in memory mode, and create no new key. Only an explicit user
  purge or a verified migration may remove or replace that file. Expose the
  retained-file state even while unpaired; its old outbox count is unknown,
  so confirmations for Logout and Clear local cache warn about possible
  unsent messages without claiming a zero count.
- **One bad record** (it fails AEAD but the key-check passes): delete that record
  only.
- **A recovered panic inside a cache call:** this is NOT a full wipe on its own,
  because a bug in our code must never destroy the history. The app switches to
  memory mode for this launch (`ErrCacheUnavailable`) and sets a sealed "check
  pending" flag. The next `Open` runs bbolt's consistency check (`tx.Check`);
  an error preserves the file in memory mode until explicit purge.
- **Every other open error** (security F10) means memory mode for this launch,
  with the file untouched and a banner. That covers a lock timeout because a
  second instance is running (bbolt is opened with an explicit
  `Options.Timeout`), as well as EACCES, ENOSPC and I/O errors.
- **Keychain unavailable or transient** (`ErrUnavailable`, a locked keyring, D-Bus
  down, a declined prompt), security F7: run in memory mode for **this launch only**.
  `cache.db` is left untouched and a banner shows. The cache is never wiped
  because of a keychain error (this mirrors R-KC-3).
- **`Wipe()`** deletes the whole cache directory: `cache.db`, compaction temp
  files and lock files. At startup, the app also deletes any temp files left by a
  crash (security F9).
- **Pairing a different phone:** detected by a sealed HMAC(kIdx, phone device ID)
  stored in `meta`. The app wipes first, then generates a new key.

### 11.7 Memory and speed budget (the product's main promise)

- **What RAM holds:**
  - the conversation list (at most 200 summaries);
  - the open thread as a window of at most 200 decrypted messages around the
    viewport;
  - an LRU of the last 3 threads.
  Everything else stays sealed on disk and is decrypted one page (50 messages)
  at a time.
- `main` calls `debug.SetMemoryLimit(100 MiB)` (a constant) so the GC stays
  tight.
- bbolt uses its default mmap and no mlock.
- **Targets (Linux, measured as PSS from `/proc/<pid>/smaps_rollup`):**
  - **≤ 150 MB** after loading 200 cached conversations, opening 10 threads and
    scrolling 1,000 messages;
  - **≤ 140 MB** after 10 minutes idle (user decision 2026-11-30, #25; was
    120 MB). Measured on real GPU, median of 3: 144 MB loaded and 137 MB idle,
    both pass (`docs/benchmarks.md`).
  - **Stretch, not a target: ≤ 120 MB idle.** Reaching it needs a patch to
    stock Fyne: freeing the HarfBuzz shaping cache (~10 MB) and loading the
    colour emoji font lazily (~18 MB at idle). It is recorded as a later option
    only; it is not scheduled, and no build drops emoji (`no_emoji` stays
    banned).
  - About 75 MB of idle PSS is file-backed (GL driver and libraries) and outside
    the app's control.
  - For reference, Messages for Web in a browser tab or Electron is typically
    400 MB or more.
- **Cold start:** the cached list is painted **≤ 1 s** after launch, before any
  network.
- QA measures these targets (step 5d). A regression of more than 10 % blocks the
  merge.

### 11.8 What this amendment changes

- It reverses "no message data on disk in v1", which was in §1, §8, R-AR-1 and
  the QA rules. Data on disk is now allowed only inside the cache, sealed under
  a keychain key.
- `docs/security.md`: R-AR-1 must be rewritten and R-AR-2 is now active, both by
  the security engineer.
- `docs/test-strategy.md` needs offline, cache, wipe and memory cases, by QA.
- Plaintext copies can still reach swap or hibernation images through RAM. That
  is out of scope, and the README notes it.

## 12. Pinned conversations (#20, decided 2026-11-28)

- **Source of truth:** the phone. `domain.Conversation.Pinned` mirrors
  `gmproto.Conversation.pinned`, set by gmclient on ListConversations and on
  conversation events. libgm v0.2611.0 has no pin or unpin request, so the desktop
  cannot change the pin on the phone.
- **Desktop pin and unpin = local overrides** that affect this computer only:
  - each conversation has a tri-state override, `inherit`, `pin` or `unpin`,
    with a timestamp;
  - each override is one sealed record in the cache `meta` bucket, keyed
    `"pin/"‖HMAC16(kIdx, "pin", convID)`, so no IDs appear in clear. Setting a
    conversation back to `inherit` deletes its record and marks a compaction;
  - when the phone's state changes to match an override, the override is dropped
    and goes back to `inherit`;
  - the overrides are wiped with the cache ("Clear local cache", logout), which
    is accepted.
- **Effective pin** = (phone pinned AND not override `unpin`) OR override `pin`.
- **Header:** at most **6** pins (`config.MaxPinned`). Phone pins come first, in
  the phone's order, then local pins by pin time. Pins beyond 6 stay in the
  normal list. Pinned conversations are **not repeated** in the list below. The
  header is the first item of the virtualised list, so it scrolls away with the
  list, as in the Android app.
- **UI contract additions (`app/view`):**
  - `Pinned() []domain.Conversation` (≤ 6, already merged and ordered);
  - `SetPinned(convID string, pinned bool)`, fire and forget;
  - `IsLocalPin(convID) bool`, for the "Pinned on this computer only" label;
  - `Conversations()` still returns every conversation. The UI leaves out the IDs
    returned by `Pinned()`, so pins beyond 6 stay in the list;
  - the context menu labels a local override "Pinned on this computer only".
- **Avatars:** contact photos with initials as the fallback, as decided in §13.
- **Fallback:** if protocol-engineer finds that `pinned` is not filled
  reliably, pins become local only (the same storage, with no phone mirror).

## 13. Contact photos (#21, decided 2026-11-29)

The user wants contact photos in v1: the pinned header first, and the conversation
list too if the memory benchmark allows it. Initials stay as the fallback
everywhere. This section replaces "initials only" in §4, §11.4 and §12.

### 13.1 Source: the phone, through the paired channel only

- **Only source:** `libgm.Client.GetParticipantThumbnail(ctx, participantIDs...)`
  (action `GET_PARTICIPANTS_THUMBNAIL`). The image bytes come back inline
  (`ThumbnailData.imageBuffer`) from the phone, over the same end-to-end encrypted
  relay as messages. No new host is contacted, so R-CO-3 still holds.
- **Never used:** `Client.DownloadAvatar(url)` and `Conversation.groupAvatarURL`.
  That is an HTTP GET of a URL chosen by the server, which is a remote avatar
  fetch (R-CO-3, T10). Group conversations keep initials in v1.
  `GetContactThumbnail` is not used either: the conversation list needs only
  participants.
- **Who gets a photo:** in a 1:1 conversation, the single participant who is not
  `IsMe`, and only when the phone reports a contact for them
  (`gmproto.Participant.contactID != ""`). The mautrix bridge applies the same
  rule. Numbers that are not contacts have no photo, so we never ask for one.
- **When:** only in `StateReady`, after the first paint, and behind the outbox
  drain. Requests go in batches of at most `config.AvatarBatchSize` (25) IDs, with
  one request in flight at a time. After `ErrPhoneNotResponding` there is a
  10-minute cooldown (`config.AvatarCooldown`). Before consent and while unpaired,
  nothing is requested.

### 13.2 Port changes

```go
// internal/domain
type Participant struct {
    ID         string
    Name       string
    IsMe       bool
    HasContact bool // phone reports a contact (contactID != ""); a photo may exist
}

type Messenger interface {
    // ...existing methods...
    // ParticipantThumbnails asks the phone for contact photos. At most
    // config.AvatarBatchSize IDs. The map holds raw image bytes for the IDs that
    // have a photo; a missing or empty entry means "no photo". gmclient drops any
    // entry larger than config.AvatarMaxInputBytes, and any entry for an ID that
    // was not in the request (R-IN-5). No libgm type leaves gmclient.
    ParticipantThumbnails(ctx context.Context, participantIDs []string) (map[string][]byte, error)
}
```

```go
// internal/app/view
// Avatar returns the conversation's photo thumbnail (120 px, already decoded
// from our own re-encoded JPEG), or nil to show initials. It never blocks: a
// miss queues a load, and AvatarChanged follows. Groups, non-contacts and
// "no photo" always return nil. With config.AvatarsInList false, the UI calls
// it for pins only.
Avatar(convID string) image.Image

// ChangeKind gains:
AvatarChanged // re-read Avatar(Change.ConvID)
```

- **Trust the answer only for what we asked (R-IN-5, MUST):** gmclient refuses a
  call with more than `config.AvatarBatchSize` IDs, and drops every response entry
  whose ID was not in that request. A buggy or hostile answer can never write a
  photo record for a participant we did not ask about, or attach a photo to the
  wrong person.
- **Batch size is measured, not tuned:** libgm allocates the whole response
  protobuf before gmclient filters it, up to 25 × 512 KiB (about 12.5 MB transient
  per batch, bounded by the relay's message size). That is accepted with one batch
  in flight. Do not raise `AvatarBatchSize` without re-running the #16 benchmark.
- `fake` returns generated test images, plus the hostile fixtures listed in §13.6.
- The cache record for a conversation gains `HasContact` per participant.

### 13.3 Processing: untrusted bytes are decoded once, in core, under limits

The new package `internal/avatar` has no Fyne and no network. It turns the phone's
bytes into a small, trusted thumbnail:

1. **Size:** the input is at most `config.AvatarMaxInputBytes` (512 KiB).
   Anything larger counts as "no photo".
2. **Format allow-list, checked on the magic bytes:** JPEG (`FF D8 FF`) or PNG
   (`89 50 4E 47 0D 0A 1A 0A`). Everything else (WebP, GIF, HEIF, SVG) counts as
   "no photo". Call `jpeg.Decode` or `png.Decode` **directly**. Never use
   `image.Decode`: it dispatches to every decoder registered in the process,
   including ones Fyne's dependencies register.
3. **Header check before decoding:** `DecodeConfig` must report a width and a
   height of at most `config.AvatarMaxSide` (1,024) and at most
   `config.AvatarMaxPixels` (1,048,576). This stops decompression bombs before
   any pixel buffer is allocated.
4. **Decode** with a `recover`. A panic or an error counts as "no photo".
   `DecodeConfig` and `Decode` both read the **same in-memory byte slice** (a fresh
   `bytes.NewReader` each time, never a second read from a stream), and the decoded
   image's bounds are checked again against the step 3 limits after decoding
   (R-IN-5, MUST).
5. **Downscale** with a centre square crop to `config.AvatarSide` (120 px, enough
   for the 60 px pin at 2× scale), using `golang.org/x/image/draw` CatmullRom.
   That module is already in `go.sum` through Fyne, so it becomes a direct
   dependency and the stack does not change.
6. **Re-encode** as JPEG at quality `config.AvatarJPEGQuality` (85). The output
   must be at most `config.AvatarMaxStoredBytes` (16 KiB), or the photo counts as
   "no photo". The phone's original bytes are never stored and never reach the UI.
   Re-encoding also strips EXIF, including GPS, from contact photos: nothing but
   pixels survives.
7. **Serial:** one decode at a time on the Controller's avatar worker. The peak
   transient allocation is bounded by step 3 plus the scaler's work buffer
   (`AvatarSide` × source height × 32 B, 3.75 MiB at 1,024 px). Measured at
   1,024² (#21 T2 and code review): about 5.3 MB for a baseline 8-bit JPEG,
   about 12 MB for a 16-bit PNG, and **about 20 MB worst case** for a
   progressive 4:4:4 JPEG (15.0 MiB) or an ADAM7-interlaced 16-bit PNG
   (16.1 MiB), each plus the scaler. It is released after the call and does not
   change the steady figure of §13.5. A test pins the worst case.
   Progressive JPEG and interlaced PNG stay **accepted**: common encoders emit
   them, and refusing them would silently show initials for those contacts.
   The lever, if the transient cost ever matters, is `AvatarMaxSide`, not the
   format: at 512 px every figure falls by about 4×. It stays at 1,024 until
   real thumbnail dimensions, seen in a live check that happens anyway, show
   they all fit in 512 px (no dedicated session or probe for this).

The UI receives only `image.Image` values decoded from **our own** re-encoded
JPEG, by the same package (`avatar.Decode`, JPEG only, with the same limits as
steps 1 to 4, MUST). The GCM-authenticated cache makes that input trusted, but the
limits stay: defence in depth costs nothing here. Fyne
never decodes bytes from the phone: no `NewImageFromReader`, `FromResource` or
`FromURI` with avatar data.

### 13.4 Cache (amends §11.3 and §11.4)

| Bucket | Key | Value (sealed) |
|---|---|---|
| `avatars` | HMAC(kIdx, "avatar" ‖ participantID)[:16] | {participantID, jpeg (empty = no photo), fetchedAt}, padded to `config.AvatarRecordSize` (16 KiB + 64 B) |

- **Key derivation (MUST):** the key is built with the same length-prefixed HMAC
  label helper as the pin and message keys, never plain concatenation of the label
  and the ID.
- **No truncation (MUST):** if a record (participantID + jpeg + fetchedAt) does not
  fit `config.AvatarRecordSize`, it is stored as "no photo". It is never truncated.
- **Same sealing as every record:** AES-256-GCM with kEnc, and an AAD bound to the
  bucket and the key (§11.2).
- **Padding:** every avatar record, including "no photo", is padded to one fixed
  size, so the file does not show which contacts have a photo or how big it is.
  The accepted leakage grows by one item: the number of avatar records.
- **Caps:** at most `config.AvatarMaxCached` (400) records, which is at most about
  6.6 MB. That counts in the 128 MB soft cap.
- **Eviction:** `Maintain()` first drops avatars whose participant is in no cached
  conversation, then the oldest `fetchedAt`, and only then messages. Every
  deletion marks a compaction (F8).
- **Refresh:** a record older than `config.AvatarRefreshAfter` (7 days) is shown
  as it is and re-asked from the phone in the background. A "no photo" record is
  re-asked on the same schedule. An empty answer for a participant who had a photo
  replaces that photo with "no photo".
- **Wipe:** the bucket goes with the cache ("Clear local cache", logout, a
  different phone, corruption), so photos follow every §11.6 rule as they are.
- **Memory-only mode** (no keychain): photos are kept in RAM only for the session,
  in the LRU of §13.5.

### 13.5 Loading and memory cost

- **Lazy:** nothing is decrypted or requested until a row or a pin is shown. The
  UI calls `Avatar(convID)` while binding a visible cell. On a miss, the
  Controller queues the conversation:
  1. it unseals the cache record (one record, off the UI goroutine);
  2. if there is none, or it is stale, and the state is Ready, it adds the
     participant to the next phone batch;
  3. when an image is ready, it emits `Change{Kind: AvatarChanged, ConvID}`. The
     UI refreshes that cell only if it is still visible.
  Requests are deduplicated, and IDs that scroll out of view before their batch is
  sent are dropped from the queue.
- **RAM:** an LRU of decoded thumbnails, `config.AvatarLRUSize` = 32 entries
  (6 pins plus about 15 visible rows, with headroom). Each entry is 120 × 120 RGBA,
  57.6 KB, so about 1.8 MB, plus about the same in GL textures. That is
  **≤ 4 MB steady** in total, plus the transient decode of §13.3, which is
  released. A cell holds one `canvas.Image` that is reused. It is set with
  `ScaleMode: smooth` and drawn round (`CornerRadius` = half the size), never
  re-created per bind.
- **Gate for the list:** pins always get photos. Photos in the conversation list
  are on only if the #16 benchmark, run with every one of the 200 conversations
  having a photo, adds **≤ 5 MB PSS** over the same run without photos. Otherwise
  `config.AvatarsInList` stays `false` and the list keeps initials. This gate
  holds whatever the margin under the targets of §11.7. The memory work stays
  in #16/#25.

### 13.6 Security and tests

- **R-CO-3 is unchanged.** Only the libgm relay is contacted. No URL is fetched,
  and #10's network trace must show no new host.
- **R-CA-10 is amended:** avatars are cached as fixed-size sealed records (§13.4);
  media stay out.
- **Logging:** never log image bytes, participant IDs or contact names (R-LG).
  Rejections are counted, without content.
- **Hostile fixtures (fake and `internal/avatar` unit tests):**
  - a PNG declaring 60,000 × 60,000 (a bomb): rejected at `DecodeConfig` with no
    large allocation (the test checks `testing.AllocsPerRun` or heap growth);
  - a truncated JPEG; GIF, WebP and SVG bytes that claim a `.jpg`; 600 KiB of
    valid JPEG; a zero-length buffer;
  - a valid 2,000 × 1,500 JPEG, which is rejected by the side limit;
  - a JPEG with a small first SOF and a larger second SOF: Go's decoder refuses
    multiple SOF markers, and the test pins that behaviour;
  - a 16-bit PNG at 1,024 × 1,024: accepted, and the test pins the ~12 MB peak (canvas + scaler);
  - a progressive 4:4:4 JPEG and an ADAM7-interlaced 16-bit PNG at 1,024²:
    accepted, and the test pins the ~20 MB worst-case peak;
  - gmclient: a response with an ID that was not requested (dropped), and a
    request of `AvatarBatchSize + 1` IDs (refused);
  - a 96 × 96 JPEG and a 512 × 512 PNG: accepted, 120 px out, ≤ 16 KiB;
  - a fuzz target `FuzzProcess` over the whole pipeline, which must never panic
    out of the package or exceed the limits.
- **Cache tests:** the canary scan (#12) covers avatar records; records are all
  one size; eviction drops orphans first; a wipe removes the bucket; memory mode
  writes nothing.
- **UI tests:** initials while loading, after "no photo", in groups and with
  `AvatarsInList = false`; a photo after `AvatarChanged`; no Fyne decode call
  takes avatar bytes.

### 13.7 What this amendment changes

- §4: "initials avatars (generated locally, never fetched)" becomes "contact
  photos from the phone, with initials as the fallback".
- §11.3 gains the `avatars` bucket; §11.4 moves avatars from "not cached" to
  "cached, padded and capped".
- §12's "Avatars" bullet is replaced by this section.
- `docs/security.md` (security-engineer, done 2026-11-29, approved): R-CA-10
  amended, T10 reworded, new R-IN-5 (decoding untrusted images with limits). The
  four MUST conditions of R-IN-5 / R-CA-10 are folded into §13.2, §13.3 and §13.4
  and are checked at code review.
- README: the leakage sentence gains "how many contact photos are cached".

## 14. Google Account (Gaia) pairing with in-app cookie paste (#26 → v1, decided 2026-11-30)

**Why.** The user's phone (Android 17) has had no QR scanner in Google Messages
for 6 to 8 months: pairing is "sign in with the Google account, then match an
emoji on the phone". Spike #26 (`cmd/gaia-spike`, build tag `gaiaspike`) paired
on the first attempt with libgm v0.2611.0 and listed 31 conversations. The
session ended after 2 minutes only because the user signed out the browser
session the cookies came from. **The user chose (2026-11-30):** cookies pasted
into a masked field in the app. No webview, no browser-profile reading, no stack
change (Go, libgm, Fyne hold).

This section **reverses** §4 "Google-account (non-QR) pairing out of scope" and
amends §1, §6, §7 and §8. QR pairing stays in gmclient and the port, but is no
longer offered in the UI (it cannot work for the user). Removing that code is a
later cleanup.

### 14.1 What libgm needs, and what we hold

- libgm cannot sign in to Google. `StartGaiaPairing` returns `ErrNoCookies`
  unless `AuthData` already holds the browser session cookies of a signed-in
  google.com account. It derives the `SAPISIDHASH` header from `SAPISID`.
- **Allow-list of cookies taken from the paste** (the mautrix connector's
  list, the same as the spike): `SID, HSID, SSID, OSID, APISID, SAPISID` are
  required, and `__Secure-1PSIDTS` is optional (a `config` list, R-GA-2). Every
  other name in the paste is dropped without being echoed. A paste over 64 KiB
  or a value over 4 KiB is refused.
- **These cookies are a session of the whole Google account** (Gmail, Drive,
  Photos), not just Messages. They are the most sensitive thing the app will
  ever hold, above today's `AuthData` keys. They are not a password, so the
  AGENTS.md rule "no password stored" still holds, but every rule below exists
  because of that blast radius.
- **After pairing**, libgm keeps a cookie jar inside `AuthData` and updates it
  from every Google response (`UpdateCookiesFromResponse`). In the spike, 3
  cookies rotated twice in 2 minutes **without** any `AuthTokenRefreshed`. So the
  session blob is the whole `AuthData` with its whole jar, and it must be
  re-saved when the jar changes, not only on token refresh (§14.4). Google also
  sets and rotates cookies that were never pasted (`SIDCC`, `__Secure-1PSIDCC`,
  `__Secure-3PSIDCC`) within minutes. The jar keeps **every** cookie libgm
  holds, not only the 7 pasted ones.

### 14.2 Port changes

```go
// internal/domain
// GoogleCookies is the allow-listed cookie set from the user's paste. Every
// formatting path prints "[redacted]" (as Secret, R-LG-5). Clear drops the map.
type GoogleCookies struct{ /* unexported map[string]string */ }
func NewGoogleCookies(m map[string]string) GoogleCookies
func (GoogleCookies) Reveal() map[string]string // gmclient only
func (*GoogleCookies) Clear()

// PairingStep gains:
PairingEmoji // Emoji holds the emoji to tap on the phone; replaces the previous one

type PairingUpdate struct {
    Step  PairingStep
    QR    Secret  // PairingQR only (QR path, not used by the v1 UI)
    Emoji string  // PairingEmoji only. Not key material, but never logged (R-LG)
    Err   error   // PairingFailed: ErrWrongEmoji, ErrCookiesRejected, timeout, cancel...
}

type Messenger interface {
    // StartGaiaPairing pairs through the Google account. gmclient takes its own
    // copy of the cookies; the caller clears its copy. The channel yields one
    // PairingEmoji, then PairingSucceeded or PairingFailed, then closes.
    StartGaiaPairing(ctx context.Context, cookies GoogleCookies) (<-chan PairingUpdate, error)
    // ...StartPairing (QR) and the rest unchanged
}

// new errors
ErrWrongEmoji       // the user tapped another emoji on the phone
ErrCookiesRejected  // Google refused the cookies (signed out, expired, not allowed)
ErrNoPhoneOnAccount // no phone with Google Messages on this account, or it is gone
ErrPhoneUnreachable // the phone did not answer (inactive for over 48 h, not responding)
ErrPairingCancelled // the user declined on the phone ("this is not me")
ErrPairingTimeout   // the phone tap did not come in time
```

**Error mapping** (libgm v0.2611.0, the same as the spike and the bridge's
`login.go`; protocol-engineer, #26):

| Stage | libgm result | Port error |
|---|---|---|
| FetchConfig / Start | `RequestError` type 16 or HTTP 401, a FetchConfig failure, `ErrCallerNoPermission` | `ErrCookiesRejected` |
| Start | `ErrNoCookies` | `ErrInvalidArgument` (a bug: no cookies passed) |
| Start | `ErrNoDevicesFound`, `ErrPhoneNotFound` | `ErrNoPhoneOnAccount` |
| Start | `ErrPairingInitTimeout` (alone, with `ErrPhoneInactive` or with `ErrHadMultipleDevices`) | `ErrPhoneUnreachable` |
| Finish | `ErrIncorrectEmoji` | `ErrWrongEmoji` |
| Finish | `ErrPairingCancelled` | `ErrPairingCancelled` |
| Finish | `ErrPairingTimeout` (any code), or the ctx deadline | `ErrPairingTimeout` |
| Finish | "unknown error pairing: %d/%s", or an unsupported key-derivation or verification version | `ErrProtocol`, with the numeric codes in a count-only diagnostic |
| any | ctx cancel | `context.Canceled` (no message) |
| after pairing | `GaiaLoggedOut` | `ErrSessionRevoked`, `CauseAuth` |

- **One emoji per attempt.** A retry is a new `StartGaiaPairing` call, which
  gives a new emoji. The UI offers "Try again" while it still holds the parsed
  cookies, up to `config.GaiaPairAttempts` (3). After that, or on cancel, the
  cookies are dropped and the user pastes again.
- **Timeouts:** `config.GaiaConfigTimeout` (30 s) for `FetchConfig`, and
  `config.GaiaConfirmTimeout` (3 min) for the phone tap. Both come from the spike.
- `PairedPhoneID` must stay stable for a Gaia session. protocol-engineer checks
  which `AuthData` field it hashes in Gaia mode (§6.3 already warns that
  `SourceID` can be an e-mail address there; it is only ever hashed).
- `Unpair` calls `libgm.UnpairGaia` when `AuthData.IsGoogleAccount()`,
  otherwise the QR unpair.
- `GaiaLoggedOut` maps to `ErrSessionRevoked` with `CauseAuth`. This already
  exists (`events.go`, the R-KC-3 delete matrix): signing that Google session
  out anywhere wipes the session and the cache.

### 14.3 Cookie parsing lives in core, not in the UI

New package `internal/gaiacookies` (no Fyne, no network), promoted from
`cmd/gaia-spike/cookies.go` with its tests:

- `Parse(paste []byte) (domain.GoogleCookies, missing []string, err error)`
  accepts a JSON object of strings, or a browser "Copy as cURL" command
  (`-H 'Cookie: …'` from Firefox, `-b '…'` from Chrome, in bash or Windows
  quoting). It keeps only the allow-list, and its errors never contain any part
  of the input.
- The caller zeroes the paste buffer right after `Parse`. Go strings cannot be
  zeroed: we drop every reference and accept the leftover heap copies (T8 scope).
- A fuzz target `FuzzParse` must never panic and never return a name outside the
  allow-list.

### 14.4 Session persistence (amends §7 and R-KC)

- **The blob** is `json.Marshal(AuthData)`, the cookie jar included. It goes in
  the same keychain item as today, as `base64(zlib(AuthData))` (§3.9), and
  nowhere else (R-GA-1). With no usable keychain (`ErrUnavailable`), the session
  is memory-only. Measured in #41 on the real save path (encodeBlob, then the
  v2 machine binding; random values, worst of 20 draws): with the 7 pasted
  cookies plus the 3 Google-set ones, 2,108 stored characters with a 300 B
  Tachyon token, 3,104 with 1 KB and 7,248 with 4 KB. No real token length has
  been measured yet. On Linux that leaves 81 % of the 16,384 cap at 1 KB; on
  darwin a 1 KB token with a rotated jar is over its 2,900 cap. The cap is
  therefore per platform, and the macOS path waits for the signed release
  (§3 point 9, amended 2026-12-05). Envelope encryption (R-KC-8) stays off.
- **Re-save on change (R-GA-6).** One save is always the whole jar, never a
  partial one. gmclient keeps a SHA-256 digest of the jar. It checks
  it every `config.CookieCheckInterval` (60 s), after `AuthTokenRefreshed`, and
  on `Close`. When the digest changes, it emits `SessionChanged`, and the
  Controller saves as it already does. A crash loses at most 60 s of rotation.
  Risk [unverified]: Google accepting a slightly older `__Secure-1PSIDTS` on the
  next launch. QA covers it with a kill-and-relaunch step in the live runbook.
- **The source browser session must stay signed in.** Signing it out revokes our
  cookies (that is what ended the spike session). The pairing screen tells the
  user to sign in in a **private window**, copy the request, and then **close
  the window without signing out**. Revoking it later from Google Account
  security ("Your devices") is the documented way to cut the app off.
- **Fatal (R-GA-7):** `GaiaLoggedOut`, or a 401/403 that is still there after
  the R-KC-3 checks, wipes in the R-CA-7 order and returns to the consent screen.
- **Logout order (R-GA-8, R-KC-5 shape):** `UnpairGaia` (best effort, 5 s), then
  always cache-key delete, cache wipe, session delete, store clear. **Logout
  does not revoke the Google session.** The screen after logout says so, and
  says how to sign that session out in the Google account (F14).

### 14.5 Network: only Google hosts

- **Host allow-list (R-GA-5, MUST):** a guard in the transport given to libgm
  refuses every request, redirects included, that is not HTTPS to
  `messages.google.com`, `instantmessaging-pa.googleapis.com` or
  `instantmessaging-pa.clients6.google.com` (the hosts libgm v0.2611.0 uses).
  The list is a constant in `config` and is re-checked on every libgm upgrade
  (R-SC-1). A lookalike-host test.
- **Proxy:** the guard runs **first**, then `http.ProxyFromEnvironment`, so the
  user's system proxy policy still applies (AGENTS.md: respect system policies).
  Through an HTTPS proxy, TLS stays end to end with Google. `check-rules`:
  `HTTPProxy` and `Transport` are set only in the guard file, and
  `http.DefaultClient`, `http.Get` and `http.Post` are forbidden (security-engineer
  adds this when G2 lands). *(This replaces the spike's "never a proxy".)*
- **Consent (R-CO-1 unchanged):** nothing is sent before the user pastes and
  clicks "Connect". `FetchConfig` is the first request, after the click.
- **Never `libgm.GetEmojiSVG`:** it builds a `fonts.gstatic.com` URL (R-CO-3).
  The emoji is drawn locally (§14.6). `scripts/check-rules.sh` forbids the
  symbol.

### 14.6 Pairing UI (replaces the QR screen in v1)

States: **Consent → Paste → Connecting → Emoji → Paired | Failed (retry)**.

1. **Consent (R-GA-4), before the field is enabled:** the cookies give full
   access to the whole Google account; they stay in the system keychain and are
   sent only to Google Messages; **logging out here does not revoke them, and
   signing out that browser session does**; use a private window. Plus the
   R-CO-1 metadata line. No socket before submit.
2. **Paste:** step-by-step instructions (private window, messages.google.com,
   sign in, developer tools, network, copy the `config` request as cURL, close the
   window **without signing out**). Then a **masked** field
   (`widget.NewPasswordEntry`, with no Copy or Cut, R-GA-3) and "Connect". It is
   the only way in: no webview, no browser cookie store, no file import
   (R-GA-11).
   - [unverified] fyne-ui-engineer checks that a multi-line cURL paste survives
     a Password entry. If not, a "Paste from clipboard" button reads the
     clipboard once, straight into `Parse`, and nothing is shown.
   - After the click, the field text, **its undo history** (Fyne ≥ 2.6 entry
     undo, F13) and the paste buffer are cleared, and the app clears the system
     clipboard. The screen says that clipboard managers keep history.
   - The result is "N of 7 cookies found", plus the missing **names** only.
     Never values.
3. **Connecting:** a spinner, and Cancel.
4. **Emoji:** the emoji large (about 96 px), "Tap this emoji in Google Messages
   on your phone", a countdown to the 3-minute timeout, and Cancel.
5. **Failed:** a reason class (wrong emoji, cookies rejected: sign in again,
   timed out, network), and "Try again" while attempts remain.

- **Emoji glyph gap (a TEST, MUST):** libgm's V1 list contains recent emoji
  (🍋‍🟩 U+1F34B U+200D U+1F7E9, 🐦‍🔥 U+1F426 U+200D U+1F525, and others).
  Fyne's bundled EmojiOneColor may not have them. If a glyph is missing, the user
  sees a box on the one screen where they must match a picture. A unit test
  renders every emoji of libgm's V0 and V1 lists with the app's fonts and fails
  on any missing glyph. If any is missing, the fix is to **bundle** those
  glyphs as local image resources (Noto Emoji, Apache 2.0, committed in the repo,
  never fetched at run time) and draw them in place of the text. That is a few
  KB, with no stack change.
- No QR widget, and no QR code path is reachable from the v1 UI.

### 14.7 Security (docs/security.md, security-engineer)

- **New top asset:** the Google account cookies, more critical than `AuthData`.
  Theft gives the whole Google account until the session is revoked.
- **Rules R-GA-1 to R-GA-11** (docs/security.md amendment A2; R-QR and T6 are
  dormant): storage (1), allow-list (2), field (3), consent (4), hosts (5),
  re-save (6), fatal wipe (7), logout (8), local emoji (9), canary (10), only
  way in (11). **R-PR-1 is raised to MUST** (dumpable 0, `RLIMIT_CORE` 0).
  Threats T13 to T16 are added.
- **R-LG-4 canary** gains `CANARY-COOKIE-…`, driven through the fake Gaia flow,
  and absent from logs and from every error string.
- **T10 / R-CO-3** list the three Google hosts. **F1** (macOS keychain ACL)
  now protects account cookies, so its priority rises at packaging.
- The README states the trade-off in one sentence, and how to revoke.

### 14.8 Tests (docs/test-strategy.md, QA)

- `fake` gains a Gaia flow. `messengertest` covers: emoji then success; wrong
  emoji; timeout; cancel during the emoji; cookies rejected; retry gives a new
  emoji; `Unpair` on a Gaia session calls the Gaia unpair; `GaiaLoggedOut` ends
  in Unpaired with `CauseAuth` and a wipe.
- gmclient: the host allow-list blocks other hosts and plain http; the guard
  blocks a non-allowed host even with `HTTPS_PROXY` set; a jar change
  triggers `SessionChanged` within the interval; the blob round-trips with
  its cookies.
- `gaiacookies`: the spike's table tests, plus `FuzzParse`.
- UI: every pairing state; the paste field is empty after Connect; no value in
  any label; the emoji glyph coverage test.
- Live runbook (#18, restarted on Gaia): pair, list, send, then kill and
  relaunch after more than 60 s (the rotation survives), logout (the device
  disappears from the phone), and the network trace shows only the three hosts.

### 14.9 Work breakdown (ticket: "Google Account (Gaia) pairing with in-app cookie paste (v1)")

| # | Owner | Task | Depends on |
|---|---|---|---|
| G1 | security-engineer | docs/security.md: the new asset, R-GA rules, T6/T10/F1, canary; then review G2 to G4 | none (start now) |
| G2 | protocol-engineer | §14.2, §14.4, §14.5 in gmclient and the port: `StartGaiaPairing`, emoji updates, attempts and timeouts, `UnpairGaia`, jar digest and `SessionChanged`, host allow-list (guard before system proxy), `PairedPhoneID` check, blob size; fake and messengertest Gaia flow; check-rules bans `GetEmojiSVG` | none (start now); review by G1 |
| G3a | go-core-engineer | §14.3 `internal/gaiacookies` from the spike, with tests and fuzz; the new `config` constants | none (start now) |
| G3b | go-core-engineer | Controller and view: `StartGaiaPairing(paste)` (parse, zero, hand over, retry budget), consent version bumped so consent is asked again, logout message (§14.4) | G2 port signature, G3a |
| G4 | fyne-ui-engineer | §14.6 screens and states, masked field (check the multi-line paste), clipboard clear, emoji glyph coverage test, bundling of missing glyphs if needed, remove the QR screen from the flow, README sentence | G3b view signature (can start against the fake once G2's port is merged) |
| G5 | qa-engineer | docs/test-strategy.md (§14.8), live runbook steps, then the #18 live run on Gaia and the network trace | G2 to G4 merged |
| G6 | release-engineer | delete `cmd/gaia-spike` once G3a is in; commit the docs | G3a |

Order: G1, G2 and G3a in parallel → G3b → G4 → G5 (#18) → v0.1.0-pre.1. Rough
size: G2 M, G3a S, G3b S, G4 M, G1 S to M, G5 M; about 2 engineer-weeks in total.

## 15. Several machines, one active, take-over (#28, decided 2026-11-30)

**Requirement (user):** the app runs on several machines, but only one is active
at a time. The others show "Paused: active on another device", offer "Use here",
and do no sync and no send while paused.

**libgm facts** (v0.2611.0, protocol-engineer, verified in source unless marked):
- Alert `BROWSER_INACTIVE` means another client took the session.
  `BROWSER_INACTIVE_FROM_TIMEOUT` and `_FROM_INACTIVITY` are **not** a take-over.
  `BROWSER_ACTIVE` means we are active again.
- `SetActiveSession` takes the session. **`Client.Connect` always calls it**
  about 3 s after connecting (`postConnect`), so any connect or reconnect steals
  the session. Nothing answers "who is active?".
- Every pairing creates its own device entry on the phone. Two Gaia pairings
  should coexist, one active at a time (**unverified for our app**: the
  two-machine live test confirms it).
- The phone confirms a take-over. The case of an offline phone is unverified.

### 15.1 Each machine pairs separately (decided; sharing is rejected)

- **Every machine has its own pairing:** its own cookie paste, from its own
  private-window sign-in (so its own Google session), its own `AuthData`, its own
  device entry on the phone, its own keychain item and its own cache key.
  Revoking one machine (signing out its Google session, or removing its device on
  the phone) leaves the others alone.
- **Sharing one session is rejected.** Two clients refreshing the same
  `AuthData` race and can get the device unpaired (R-PR-3). The account cookies
  would have to travel between machines. One revoke would kill every machine.
  And the phone would see a single device, so "active elsewhere" would not exist.
- **MUST:** the session blob is never exported, imported, copied or synced. The
  keychain item must not be synchronizable (iCloud Keychain on macOS; go-keyring
  writes local generic passwords: verified by security-engineer, R-MM-1). The
  cache key is the same.
- **The blob is bound to the machine (R-MM-2, F16).** The user's own tools can
  recreate a shared session behind our back: a synced password database, a
  Migration Assistant copy of the login keychain, or a restored backup. So the
  saved session carries `HMAC("dev.messagesnative.app/machine/v1", OS machine
  ID)` (`/etc/machine-id`, or `IOPlatformUUID` on macOS; never a random ID in
  preferences, which migrate too), and the keychain account name is derived from
  it. A blob from another machine is **never used and never deleted** (a delete
  could sync back and unpair the other machine). The app shows "This session
  belongs to another computer. Pair this one." Owner: go-core-engineer (session
  load, M2).
- **No remote erase.** Revoking a machine stops its access to new messages and
  to the account. It does not erase that machine's local cache; only that
  machine can (its next "Use here" wipes, R-GA-7). The README must not promise
  remote erase.

### 15.2 States

The domain keeps `StateActiveElsewhere` and gives it a meaning: **Paused**. It
gains a cause, so the UI can tell why.

```
                 BROWSER_INACTIVE (displaced)
   Ready ───────────────────────────────────────> Paused{CauseDisplaced}
   (Active)       gmclient DISCONNECTS, keeps the session    │
     ▲                                                       │ "Use here"
     │  first data or BROWSER_ACTIVE                         ▼
     └──────────────────────────────────────── TakingOver (Connect → SetActiveSession)
                                                     │ no confirmation in
                                                     │ config.TakeOverTimeout (30 s)
                                                     ▼
                                           Paused{CauseTakeOverFailed}: notice
                                           "The phone did not confirm. Try again."
   launch, under the start policy (§15.3) ──> Paused{CauseStartedPaused}
   BROWSER_INACTIVE_FROM_TIMEOUT / _FROM_INACTIVITY ──> stay Ready: re-arm with
                                                       SetActiveSession (no pause)
```

- **A paused machine is disconnected, by design.** If it stayed connected, any
  network blip would make libgm reconnect, and the reconnect would silently take
  the session back (`postConnect`). The two machines would then steal it from
  each other in a loop. Disconnecting also stops the long-poll, which saves
  memory and battery.
- **Nothing automatic ever takes the session from another machine.** The
  watchdog, reconnect-on-network-change and wake-from-sleep act only while the
  machine is Active (Ready, Reconnecting, PhoneOffline). Only "Use here" leaves
  Paused.
- `UseHere()` on a paused, disconnected client means `Connect`. On a connected
  one it is `SetActiveSession`, as today.
- Today's code maps all three INACTIVE alerts to ActiveElsewhere
  (`gmclient/events.go handleAlert`). That is fixed: only `BROWSER_INACTIVE`
  pauses.

### 15.3 Start policy: always start paused (user decision, 2026-11-30)

Because connecting steals the session, **a launch never connects.** The app
opens on the cache in `Paused{CauseStartedPaused}`, with a clear "Use here"
action. "Use here" connects; libgm's `postConnect` calls `SetActiveSession`; the
other machine gets `BROWSER_INACTIVE` and pauses (§15.2).

- **Wake from sleep and network changes** follow the same rule as
  displacement: an Active machine may reconnect, which is its own session coming
  back. A Paused machine never connects by itself.
- **Right after pairing** the machine connects (that is the user acting on that
  machine), so a fresh pairing is Active.
- **Rejected:** "resume as left" (the architect's recommendation) and "last
  launched wins". An **"auto-connect on launch" setting** may come after v1. It
  is not in v1: nothing needs it, and it would bring back the silent steal the
  user ruled out.
- No new preference is stored. The start state is always Paused.

### 15.4 What a paused machine does

| Area | While Paused |
|---|---|
| Network | None: disconnected. No requests, no photo fetches, and no cookie rotation (the jar was saved when it was displaced) |
| Cache | Fully readable: list, threads, pins, photos. No writes from the phone (nothing arrives) |
| Compose / send | Composer disabled, with the hint "Paused. Use here to send". Nothing new is queued |
| Outbox | Existing items stay Queued and are not drained. After a take-over they drain under the normal rules (§11.5; R-CA-9 holds because the pairing is this machine's own) |
| Notifications | None (out of v1 scope anyway; a paused machine never emits any) |
| UI | A status bar banner "Paused: Messages is active on another device", with the "Use here" button. A spinner while TakingOver. The TakeOverFailed notice |
| After a take-over | The usual Ready path: refresh the list, then the open thread from the phone; the cache catches up with what came in elsewhere |

### 15.5 Interactions

- **GaiaLoggedOut or a revoke** reaches only a connected machine. A paused
  machine finds out at its next "Use here": the connect fails with 401 or
  `GaiaLoggedOut`, then R-GA-7 wipes in the R-CA-7 order and shows the consent
  screen. Until then its cache stays readable on that machine. Security-engineer
  rules on whether that is acceptable (my view: yes, within T8; it is the
  user's own machine and the cache key is in their keychain).
- **Pairing a new machine** makes it active (its connect steals). The old
  machine gets `BROWSER_INACTIVE` and pauses. Nothing else is needed.
- **Logout on one machine** unpairs only that machine's device and wipes only
  that machine. The others are untouched.
- **The single-instance lock** (R-PR-3) stays per machine. It is unrelated.

### 15.6 Work breakdown (ticket: "Multi-machine: one active client, others paused, take-over")

| # | Owner | Task | Depends on |
|---|---|---|---|
| M1 | protocol-engineer | Split the alerts (only `BROWSER_INACTIVE` pauses; the others re-arm). On displaced: disconnect and keep the session, with no reconnect or watchdog. `UseHere` connects when paused; take-over timeout; `ConnCause` values (Displaced, StartedPaused, TakeOverFailed); fake and messengertest | G2 (same gmclient files) |
| M2 | go-core-engineer | Start paused (§15.3): `Start()` never calls Connect when a session exists; it goes to Paused{StartedPaused}. Wake and network reconnects only while Active. Connect right after pairing. No drain or photo fetch while paused. Remove the auto-connect step of §7 ("found → Connecting"). Machine binding of the session (R-MM-2): the bound keychain account, and a foreign blob ignored, never deleted, with its notice | M1 |
| M3 | fyne-ui-engineer | Paused banner text, composer disabled while paused, TakingOver spinner, TakeOverFailed notice, uipreview states | M2 (can start against the fake after M1) |
| M4 | security-engineer | Review §15: no blob export or sync, non-synchronizable keychain item (macOS check), the paused cache after a remote revoke, no automatic take-over (a test) | none (start now) |
| M5 | qa-engineer | Tests: alert split, take-over timeout. R-MM-3: in every Paused cause, a network change, a wake, watchdog ticks, the reconnect timer, a launch, and an outbox ready to drain give 0 Connect, 0 SetActiveSession, no photo request and no cookie save. A foreign-machine blob test (R-MM-2). Two-machine live test (two pairings coexist, take-over both ways, phone offline during take-over, sleep and wake) folded into the #18 run | M1 to M3, with G5 |

Size: M1 M, M2 S, M3 S, M4 S, M5 M; about 1 engineer-week on top of §14.

### 15.7 Combined order for #27 (Gaia pairing, §14.9) and #28 (§15.6)

1. **Now, in parallel:** G1 + M4 (security-engineer), G2 (protocol-engineer),
   G3a (go-core-engineer).
2. **After G2:** M1 (protocol-engineer, the same gmclient files) and G3b
   (go-core-engineer).
3. **After G3b and M1:** M2 (go-core-engineer); G6 removes `cmd/gaia-spike`.
4. **After M2:** G4 + M3 (fyne-ui-engineer, one pass over the pairing screen,
   the status bar and the composer).
5. **After everything is merged:** G5 + M5 (qa-engineer): the test strategy, then
   the #18 live run on Gaia, with the two-machine test: two pairings coexist,
   both start paused, take-over both ways, phone offline during a take-over,
   sleep and wake, and a kill and relaunch after more than 60 s.
6. Then v0.1.0-pre.1.

Total: about 3 engineer-weeks, with protocol-engineer on the critical path
(G2 → M1).
