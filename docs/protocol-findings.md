# Google Messages protocol — findings for `internal/gmclient`

Author: Protocol/Backend · Date: 2026-11-28 · Status: research, no code yet.
Source studied: `github.com/mautrix/gmessages` @ `6d8ba56` (2026-11-26). **Pinned release: v0.2611.0** (2026-11-16, same API; mautrix uses calendar versions, v0.7.0 is a 2025-09 release with the old ctx-less API),
`pkg/libgm` (the library) and `pkg/connector` (the Matrix bridge that uses it, our best usage reference).
Complements ADR-001 (`docs/architecture.md`); does not change the stack.

## 1. How the protocol works (verified in source)

- **Transport:** HTTPS to `instantmessaging-pa.googleapis.com` (Tachyon relay). Requests are
  protobuf / pblite; receiving is a **long-poll** HTTP stream (`longpoll.go`), not a websocket.
  The phone is the real endpoint; Google relays.
- **Payload crypto:** `AuthData.RequestCrypto` = AES-CTR + HMAC keys generated client-side
  (`NewAuthData()`). Every request/response to the phone is encrypted with them on top of TLS.
- **QR pairing:** `StartLogin(ctx)` registers a relay, starts the long-poll, and returns a URL.
  **The QR URL embeds the AES and HMAC keys** (`GenerateQRCodeData`). The QR expires after
  ~30 s; refresh with `RefreshPhoneRelay()` (bridge allows a few attempts, then times out).
  When the phone scans, libgm calls `PairCallback` (if set) or emits `events.PairSuccessful`.
- **After pairing:** the bridge does `Disconnect()`, persists `AuthData`, waits, then `Connect()`
  with a fresh client. libgm itself sleeps 2 s before reconnecting "or the phone unpairs us".
- **Session = `AuthData` (JSON):** AES/HMAC keys, ECDSA `RefreshKey` (JWK, private key),
  `TachyonAuthToken` + expiry, Browser/Mobile device IDs, session/pairing UUIDs, cookies
  (Google-account pairing only). This is the whole secret; it must be treated like a password.
- **Token refresh:** libgm refreshes the Tachyon token itself, signs with `RefreshKey`, then emits
  `events.AuthTokenRefreshed` → we must re-save `AuthData` to the keychain each time.
- **Liveness:** libgm pings the phone ("ditto pinger") and emits `PhoneNotResponding` /
  `PhoneRespondingAgain`, `PingFailed`, `NoDataReceived`.
- **Only one active web session** per phone. Another Messages-for-Web tab taking over shows up as
  a `UserAlertEvent` (`BROWSER_INACTIVE*`); `SetActiveSession(ctx)` reclaims it.

## 2. Exact API to use (corrects/confirms ADR-001 §6)

| Need | libgm call / event |
|---|---|
| New session | `libgm.NewAuthData()` → `libgm.NewClient(auth, nil /*PushKeys*/, zerolog.Logger, exhttp.ClientSettings)` |
| Pre-pair config | `cli.FetchConfig(ctx)` before `StartLogin` (bridge does this) |
| QR | `StartLogin(ctx) (qrURL string, err)`, refresh `RefreshPhoneRelay() (string, error)` every 30 s |
| Pair done | `cli.PairCallback.Store(&fn)` (preferred) or `events.PairSuccessful` |
| Connect | `Connect(ctx)`; `Reconnect(ctx)`; `Disconnect()`; `IsConnected()`, `IsLoggedIn()` |
| Ready | `events.ClientReady{SessionID, Conversations}` (initial list arrives here) |
| List convs | `ListConversations(ctx, *gmproto.ListConversationsRequest)` |
| Messages | `FetchMessages(ctx, convID, count int64, cursor *gmproto.Cursor)` |
| Send | `SendMessage(ctx, *gmproto.SendMessageRequest)` — see §3 |
| Incoming | `*libgm.WrappedMessage{Message, IsOld}`, `*gmproto.Conversation`, `*gmproto.TypingData`, `*gmproto.Settings`, `*gmproto.UserAlertEvent` |
| Fatal | `events.ListenFatalError` (wraps `ErrPairingKeysRejected`, `ErrPairingPermissionDenied`, HTTP 401/403), `*gmproto.RevokePairData` (unpaired from phone), `events.GaiaLoggedOut` |
| Transient | `events.ListenTemporaryError`, `events.ListenRecovered` |
| Logout | `Unpair(ctx)` (picks Bugle vs Gaia path itself) |

Event handler rule (libgm doc comment): **the handler runs synchronously and must not make
outgoing requests or block.** gmclient must copy events onto a buffered channel and return.

## 3. Things the ADR contract does not yet capture

1. **Sending needs more than `convID` + text.** `SendMessageRequest` needs `MessagePayload.ParticipantID`
   = the conversation's `DefaultOutgoingID`, and `SIMPayload` from the SIM card matching that ID.
   SIM cards arrive in the `*gmproto.Settings` event. → gmclient keeps an in-memory
   `convID → outgoingID` and `outgoingID → SIM` map; still fits `SendText(ctx, convID, text)`.
2. **Tmp IDs:** generate with `libgm/util.GenerateTmpID()`; set `TmpID`, `MessagePayload.TmpID`,
   `TmpID2`. The echoed message carries the tmp ID, which is how the optimistic message is matched.
3. **`IsOld` messages** are replays on reconnect: update the store, never notify as new.
4. **Dedup:** libgm already dedups by message/conv ID; the store should still upsert by ID.
5. **Receive stalls:** the bridge has a watchdog: on no data → `SetActiveSession`, then `Reconnect`.
   We need the same in gmclient (internal, not in the port).
6. **Messages may arrive before `ClientReady`/`ListConversations`;** the store must accept a message
   for an unknown conversation (fetch the conversation lazily).
7. **ConnState values** to map: Connecting, Connected, PhoneNotReachable (PhoneNotResponding),
   Reconnecting (ListenTemporaryError), Unpaired (fatal/revoked), Error. Suggest adding
   `Reconnecting` and `Unpaired` to `domain.ConnState`.

## 4. Risks

| Risk | Impact | Mitigation |
|---|---|---|
| **Go version:** module requires `go 1.26`, toolchain `go1.27.4`. ADR says Go ≥ 1.23. **Go is not installed on this machine.** | Build fails | Update ADR/README prerequisite to Go ≥ 1.26; install Go before step 1. |
| Importing libgm means importing the bridge module `go.mau.fi/mautrix-gmessages` (pulls `maunium.net/go/mautrix` into go.sum; libgm itself only uses `go.mau.fi/util/*`, protobuf, zerolog, uuid). | Bigger dependency graph, AGPL | Accept; pin the release tag (`v0.2611.0`) and update deliberately. |
| Unofficial protocol; Google changes it (repo had commits 2 days ago). | Pairing/send breaks without notice | Pin, keep libgm only in gmclient, watch upstream releases; surface "protocol error" state clearly. |
| **QR contains the encryption keys.** | Anyone who photographs/screenshots the QR within 30 s, or a log containing the URL, can impersonate the pairing | Never log the QR URL; render it only in the window; clear it after pairing/timeout. |
| `AuthData` contains a private key + tokens. | Theft = full message access until unpaired | Keychain only (as ADR); zero the in-memory blob after save where possible; never include it in errors (`fmt.Errorf("%w")` with AuthData is forbidden). |
| libgm logs decrypted payloads at debug/trace (`logContent`, settings event logs base64 data). | Message bodies on disk/terminal | Give libgm `zerolog.Nop()` by default; when debug is on, cap libgm at Info level. Our own logs redact. |
| Keychain size: AuthData JSON is a few KB. macOS Keychain fine; Secret Service fine; go-keyring has a ~3 KB limit on **Windows only**. | n/a for Linux/Mac | Note only. |
| Single active web session: user opening messages.google.com elsewhere kicks us. | Silent stop of receiving | Map `BROWSER_INACTIVE` alert to a status "Active in another window — Use here" button calling `SetActiveSession`. |
| Pair-then-reconnect timing: reconnecting too fast unpairs. | Flaky first login | Follow bridge: `Disconnect`, save, wait ≥2 s, new client, `Connect`. |
| Google-account (Gaia) pairing needs browser cookies. | Would require handling Google cookies | Out of scope (ADR already excludes it). Keep it out. |
| ToS: unofficial client of a Google service. | Account/feature risk for user | State it in README; user decision already taken with the stack. |

## 5. Proposed module boundary (inside ADR-001 layout)

```
internal/gmclient/
  client.go     New(store SecretStore-agnostic: takes []byte blob or nil), Connect, Disconnect, Unpair, SessionBlob
  pairing.go    StartPairing: FetchConfig, StartLogin, 30 s RefreshPhoneRelay loop, PairCallback → PairingUpdate chan
  events.go     libgm event handler: non-blocking hand-off to a buffered chan; maps to domain.Event
  convert.go    gmproto.Conversation/Message/Participant → domain types (pure, unit-tested with fixtures)
  send.go       SendText: outgoingID + SIM lookup, tmp ID, SendMessageRequest
  routing.go    in-memory convID→outgoingID, outgoingID→SIM (filled from Conversation + Settings events)
  watchdog.go   receive-stall recovery (SetActiveSession → Reconnect)
  errors.go     classify libgm errors: fatal-unpaired / transient / phone-offline
```

Contract notes:
- `SessionBlob()` returns `json.Marshal(cli.AuthData)`; the Controller saves it on `PairSuccessful`
  and on every `AuthTokenRefreshed` (gmclient emits a `domain.SessionChanged` event for that,
  so the app layer never sees libgm types).
- gmclient never touches the keychain itself; `app` owns `session`. Keeps secrets flow in one place.
- No libgm or gmproto type escapes the package; tests for `convert.go` use recorded protobuf fixtures
  with **fake** content only.

## 6. Ready to start when the plan lands

Step 4 (gmclient) can begin as soon as step 1 (go.mod) and step 2 (domain port) exist. First PR:
`convert.go` + `errors.go` with unit tests (no network), then pairing against a real phone.

## 7. Implementation notes from #5 (verified against v0.2611.0)

Corrections to the sections above, found while implementing `internal/gmclient`:

- **Tmp IDs are random UUIDs.** `util.GenerateTmpID()` returns `uuid.NewString()` ("matches what the
  native app does"). The "tmp_" + digits format is from older libgm. `domain.NewTmpID` follows.
- **No "keys rejected" / "permission denied" sentinels in v0.2611.0** (`ErrPairingKeysRejected`,
  `ErrPairingPermissionDenied` were added later on master). Session-fatal errors at this version, as the
  bridge treats them: `events.ErrRequestedEntityNotFound`, `events.ErrInvalidCredentials`, HTTP 401/403 on
  polling, `RevokePairData`, `GaiaLoggedOut`. Add the newer sentinels when libgm is upgraded.
- **`events.ClientReady` is never emitted.** Ready = `Connect` returned; `BROWSER_ACTIVE` restores Ready
  after `BROWSER_INACTIVE*`.
- **`Connect(ctx)` ties the long poll to ctx.** gmclient passes its own lifetime context, so a caller's
  timeout cannot silently kill the connection.
- **Timestamps:** messages and conversations are in microseconds; the paging cursor `LastItemTimestamp` is
  in milliseconds.
- **Status ranges:** 1–99 outgoing, 100–199 incoming, 200–299 tombstones (skipped);
  `MESSAGE_DELETED` / `OUTGOING_DELETED` become `MessageDeleted`.

### R-LG-1 audit of libgm log calls (v0.2611.0)

A level cap at Info is **not enough**. These Warn/Error sites carry content:

| Site | Level | Field | Content |
|---|---|---|---|
| `event_handler.go:360` | Warn | `evt_data`, `decrypted_data` | base64 of the **decrypted payload** (unknown event types) |
| `longpoll.go:724` | Warn | `data` | raw long-poll block |
| `longpoll.go:548` | Error | `resp_body` | HTTP response body on 401/403 |
| `session_handler.go:423,425` | Error | `message_ids` | message IDs |
| `client.go:424` | Error | `device_id` | device ID |
| `pair_google.go:395` | Warn | `devices` | device list (Gaia pairing, unused here) |

Mitigation in `gmclient/logging.go`: libgm gets `zerolog.Nop()` by default. With `LibgmDebug`, it is capped
at Info **and** every line goes through an allowlist writer that keeps only `level`, `time`, `message`
and `component`. Tests: `TestLibgmLoggerKeepsOnlyAllowlistedFields`, `TestCanaryNeverLogged` (R-LG-4).

### Offline testing

`gmclient` talks to libgm through an internal `protocol` interface (`protocol.go`); `libgm_protocol.go` is
the only adapter. Tests replace it with a synthetic fake phone (`fakeproto_test.go`) built from `gmproto`
messages with fictional data, so `messengertest.Run` runs offline under `-race` and **no capture is
needed** (ADR §10.2). The live run (build tag `integration`, `GM_LIVE=1`, `SendTo(GM_LIVE_CONV_ID)`) is
still to be written once a throwaway phone is available.

### Live-run checklist (throwaway phone; conditions in docs/security.md decision for the live test)

Run through the real app's pairing window, with an in-memory SecretStore, LibgmDebug off, never in CI, and end
with Unpair plus a check on the phone that the device is gone.

1. Pair by QR, Connect, reach Ready; `ListConversations(25)` and `FetchMessages(newest, 50)` return data.
2. `SendText` to the test thread: Sending → Sent → Delivered, and the echo carries our tmp ID.
3. **Tmp ID on fetched history (#13 crash recovery).** Send a message, wait 10 s, then fetch the newest page
   (`FetchMessages(conv, nil, 50)`). Our message must carry the same `TmpID`. Source evidence says yes: the bridge
   resolves pending sends from fetched history by `msg.TmpID` for up to 24 h (`connector/backfill.go:66,158` at
   v0.2611.0), and gmclient copies `TmpID` from every message, live or fetched. Also check it after an app restart
   (a new libgm client), which is the crash case. If it fails, tell go-core-engineer: resolveUnknown then needs a
   fallback match (text + FromMe + time window).
4. Paging: `FetchMessages(conv, RefOf(oldest), 50)` returns older messages and no overlap.
5. Open messages.google.com in a browser: ActiveElsewhere; "Use here" returns to Ready.
6. Phone in airplane mode: PhoneOffline, then Ready when back. Laptop offline: Reconnecting/Error with CauseNetwork.
7. Delete a message on the phone: MessageDeleted.
8. Leave it running past a token refresh: SessionChanged, and PairedPhoneID unchanged.
9. Remove the device on the phone: Unpaired with CauseAuth.
