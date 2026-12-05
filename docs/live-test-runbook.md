# Live end-to-end run with a real phone (C2, ticket #18)

Owner: Protocol/Backend · Run with the user present · Linux (Fedora Atomic host, distrobox `claude`)

This is the security review's check C2: the real app, the real Google relay, a real phone. It never runs in CI.
Each step gives the exact command and the PASS rule. Evidence is **redacted**: counts and yes/no answers only.
Never paste tokens, QR URLs, phone numbers, names or message text into the report or a chat.

## 0. Conditions (agreed with security-engineer)

- A **throwaway phone and Google account** when available. The target thread is the user's own second number,
  or another throwaway; never a real contact without consent.
- Google Account pairing uses the app's **masked paste field** and a phone emoji confirmation. Use a private
  browser window to sign in, copy only the `config` request as cURL, close the window without signing out,
  and paste only into the app. Never put the request or cookies in a terminal, file, chat, screenshot, or report.
  Delete the copied request from any clipboard manager history after Connect.
- **libgm logging stays off** (the app has no debug flag; nothing is set).
- **Keychain:** the real Secret Service entries under `dev.messagesnative.app`: this machine's bound
  `session-<tag>` and `cache-key-<tag>`, plus the legacy `session` and `cache-key`. The read-only C2 helper
  uses the app's machine binding and reports **byte counts only**. All four must be empty before and after;
  an unavailable keychain or machine binding stops the check.
- Never in CI. The run ends with **Log out** plus a check on the phone that the device is gone.
- `scripts/live-c2-check.sh` prints only counts. Its trace holds only `socket()` calls and lives in
  `$XDG_RUNTIME_DIR` (tmpfs, 0700). It is deleted at the end.
- The host preflight checks `free -m` **available** memory; stop if it reports under 2560 MiB. The Sprite
  build and empty-session network check use no real cookies or phone and run before the user arrives.

### 0.1 Daily-driver phone (security-engineer's conditions A–H)

The user has no throwaway phone. Security-engineer accepted a run on the **daily-driver phone** only with
these conditions, after the user has heard and accepted the risk statement (held by chief-of-staff):

**Disk-swap waiver (E1W, 2026-12-05):** the 2026-12-01 hold is lifted. Asked through chief-of-staff whether to
waive the active plaintext disk swap and approve the run, the user answered on 2026-12-05: "1. I dont care about
this. 2. Approved". This host keeps `/var/swap/swapfile` (unencrypted disk) active next to `/dev/zram0`, and the
disk has no full-disk encryption.
**Residual risk the user accepted:** while the app runs, memory pages holding the pasted Google cookies, the
session (Tachyon token, keys) and decrypted message text can be written to the swapfile in plaintext. They can
stay there after the run, after logout and after a swapoff, until overwritten. Anyone who later reads this disk
offline (theft, disposal, a backup or image of the swapfile) may recover them. Logout and revoking the
private-browser session (§3 steps 1 and 5) end the cookies' and session's validity; they do not erase the copies.
The waiver covers only this host's `/var/swap/swapfile`, active next to zram, for this run. Every other condition stays in force: E1's swap query
must still succeed, no suspend or hibernate, E2, A–D and F–H. Do not change this host's swap during the run, and
never inspect or copy the swapfile. Export `C2_DISK_SWAP_WAIVER=2026-12-05` in every terminal that runs
`live-c2-check.sh`; any other value stops E1.

- **A. Sends** go only to a note-to-self thread (the user's own number) or one person who agreed. Never a real contact.
- **B. No screenshots,** screen recording or agent screenshot tools during the run: real names and messages are on screen.
- **C. The report has counts only:** no names, numbers, text, QR URL or tokens.
- **D. The disk check greps our random markers only.** Nobody opens, copies or inspects `cache.db`.
- **E. Full-disk encryption, or its documented waiver.** This computer has no full-disk encryption, so security-engineer
  **waived E under E1–E3**. The user must also accept the added risk sentence (chief-of-staff reads it to them).
  No suspend and no hibernate during the run (a hibernation image writes decrypted memory to disk).
  - **E1.** `preflight`, the check immediately before cookie paste, and `endcheck` each require a successful
    `swapon` query showing only `/dev/zramN` devices. Any disk/non-zram swap, no zram, or failed query stops
    the gate. Do not open the private browser or local app before E1 is restored. No test data may enter before it.
    Under the user's waiver (E1W above), `/var/swap/swapfile` next to at least one zram device is reported as
    waived instead of stopping. Any other swap, no zram, a failed query, or a waiver value other than
    `2026-12-05` still stops the gate.
  - **E2.** No snapshot or backup captures home during the run. The user pauses any backup tool (Déjà Dup, restic,
    timeshift…). The snapshot counts from `preflight` and `endcheck` must be **equal**. btrfs needs root, so the user
    runs `sudo btrfs subvolume list -s /var/home | wc -l` before and after (the script says so). If a snapshot or backup
    happened anyway: record **E-FAIL**, and the user deletes that snapshot, or the backup copy of
    `~/.cache/messages-native` and `~/.local/share/keyrings`.
  - **E3.** The report states: "no full-disk encryption: E waived under E1–E2; disk swap waived by the user on
    2026-12-05 (E1W)".
- **F. L5 build only** (the disk cache exists only while paired).
- **G. The mandatory end sequence** is in §3, with a manual fallback if any step fails.
- **H. Dropped:** the messages.google.com "Use here" step (it would disturb the user's real web session). The airplane-mode step stays optional.

Real data note: with a daily driver, up to about 25 conversations and 500 recent messages are cached (sealed) during
the run, and their names and numbers are on screen. Pairing adds a device; it does not unpair the user's other web
clients, but only one is active at a time: their own Messages for web shows "Use here" until §3 restores it.

## 1. Before the user arrives (operator)

**Dependency:** use the reviewed Gaia pairing and L5 cache fix on the exact build under test. Do not run
an older QR build. Record the commit hash and a clean source state before the live run. If any gate is missing,
stop and resolve it with security-engineer.
These host commands run only in the readiness window chief-of-staff agrees with the user, with the disk-swap
waiver exported (E1W, §0.1); without it the preflight stops while the current swapfile is active. The reviewed M3
paused/Use here UI is also required for the restart check.
C2.1 runs with `GODEBUG=netdns=go` (set by the script), so every DNS lookup shows up as an AF_INET(6) socket.

```sh
cd ~/AgentsRoom/messages-native
git rev-parse --short HEAD
scripts/sprite.sh run 'bash scripts/c2-sprite-preconsent.sh'   # build and 35 s no-network check on the Sprite; no real cookies there
mkdir -p bin && rm -f bin/c2-keychain   # remove an older test helper; a failed build then leaves no helper
distrobox enter claude -- env PATH=/usr/local/bin:/usr/bin:/bin go build -o bin/c2-keychain ./cmd/c2-keychain
export C2_DISK_SWAP_WAIVER=2026-12-05   # E1W, §0.1: the user's disk-swap waiver; also in terminal B
./scripts/live-c2-check.sh preflight   # on the HOST: RAM available, E1, snapshots, all four keychain entries 0, cache absent
distrobox enter claude -- env PATH=/usr/local/bin:/usr/bin:/bin make build   # local GUI binary from the same tree
sudo btrfs subvolume list -s /var/home | wc -l   # the user runs it: note the count (E2)
```

If an entry is not 0 bytes, or a cache exists, stop: a previous session is present. Log it out first.
Generate the two markers for this run (random, never reused) and write them down:
`M1=C2SEND$(openssl rand -hex 3)` for the message we send, `M2=C2RECV$(openssl rand -hex 3)` for the reply,
`M3=C2KILL$(openssl rand -hex 3)` for the crash test.

## 2. Checks

Terminal A runs the app; terminal B runs the checks. Both are inside `distrobox enter claude`, in the repo.

| # | Check | Steps | PASS when |
|---|---|---|---|
| C2.1 | **No network before consent** | A: `./scripts/live-c2-check.sh start`. Wait on the consent screen for 30 s; do not click **I understand, continue** or **Connect**. B: `./scripts/live-c2-check.sh net` | `internet sockets so far: 0` before Connect, and > 0 after Connect |
| C2.2 | **Gaia pairing** | B: `./scripts/live-c2-check.sh e1` immediately before any private-browser sign-in or cookie paste; stop if it fails. Accept the consent screen. In a private browser window sign in to `messages.google.com`, copy the `config` request as cURL, close the window **without signing out**, paste it into the masked app field and click **Connect**. Tap the matching emoji in Google Messages on the phone within 3 min. Clear clipboard-manager history. | E1 passes again; status reaches Connected; B: `keychain` shows **bound session** > 0 and **bound cache-key** > 0; legacy accounts remain 0. **P12 (#41, R-KC-7):** record the **bound session** byte count (the stored characters) and its margin to the Linux cap of 16,384; under 10 % goes to go-core-engineer and security-engineer. No cookie value appears in output or report |
| C2.3 | **List and history** | Wait for the list. Open the target thread, scroll up past the first page | List shows conversations; older messages load with no gap or duplicate |
| C2.4 | **Send** | In the target thread send a text containing `M1` | Sending → Sent → Delivered in the app; the target phone receives it once |
| C2.5 | **Receive** | From the target phone, reply with a text containing `M2` | It appears live in the open thread |
| C2.6 | **Encrypted at rest** | B: `./scripts/live-c2-check.sh disk "$M1" "$M2"` | `markers in plain text on disk: none`, `cache.db: present (600 mode, dir 700)` |
| C2.7 | **Tmp ID kept in history (#13)**: crash mid-send | Send a text containing `M3`, and within 1 s run in B: `pkill -KILL -x messages-native`. Look at the target phone. Restart (A: `./scripts/live-c2-check.sh start`) | If the phone got it: the app shows it **Sent/Delivered**, not Unconfirmed, and there is no duplicate → **tmp ID survives in fetched history**. If the app shows Unconfirmed while the phone got it → FAIL: tell go-core-engineer (#13 needs a fallback match). If the phone did not get it: Unconfirmed is correct; repeat once |
| C2.8 | **Restart keeps the session** | Close the app normally, start it again | Opens paired with no new cookie paste or emoji prompt; cached list appears at once. If this build starts paused, click **Use here** and then require Connected |
| C2.9 | **Logout wipes** | Account menu › **Log out…** › confirm. B: `./scripts/live-c2-check.sh keychain` and `./scripts/live-c2-check.sh disk "$M1" "$M2" "$M3"` | All four entries 0 bytes; `cache.db: absent`; no marker. App back on the consent screen |
| C2.10 | **Phone shows device removed** | On the phone: Messages › Device pairing | This computer is no longer listed (if it is, remove it there and record FAIL for remote unpair) |

Optional, if time allows (record them, they do not gate C2):
- Turn on airplane mode on the phone, then off: the status shows "Phone not reachable", then Connected.
- Pins (#20): pin a conversation on the phone, then unpin it. Record whether the change reaches the desktop live
  (a conversation event) or only after a restart. gmclient maps the phone's `pinned` flag on both paths.

### 2.1 Contact photos (#21): assumptions only a live run can confirm

The port (`ParticipantThumbnails`, ADR §13.2) was built against libgm v0.2611.0 and unit tests only.
Record each line as CONFIRMED / WRONG with counts and sizes only: never a photo, a participant ID,
a contact name or a screenshot of the list. They do not gate C2; a WRONG line goes to
protocol-engineer.

| # | Assumption | How to see it during C2.3 | If wrong |
|---|---|---|---|
| P1 | `GET_PARTICIPANTS_THUMBNAIL` takes **participant** IDs and answers each entry with the **same** ID as `identifier` | Pinned 1:1 contacts show a photo, not initials | Every entry is dropped as unrequested: initials everywhere |
| P2 | Saved contacts carry a non-empty `contactID`; plain numbers carry none | A saved contact gets a photo; a number not in contacts keeps initials | Wrong people asked for, or nobody |
| P3 | Photos come inline as **JPEG or PNG**, at most **512 KiB** and **1,024 px** a side | Photos show for contacts that have one on the phone | WebP/HEIF or larger: initials (refused by `internal/avatar`) |
| P4 | A contact with **no** photo gets no entry or an empty one, not a generated letter tile | That contact shows our initials | We would show Google's tile instead of our initials |
| P5 | A batch of up to 25 IDs answers within `config.RequestTimeout` | No "phone not reachable" cooldown during the run | Every batch fails into the 10-min cooldown |
| P6 | An unknown or stale participant ID gets an empty answer or "not found", never a session failure | Session stays Connected through the photo batches | gmclient maps "not found" here to a protocol error, never a logout; report it anyway |
| P7 | No new host: the photo request goes over the existing relay | C2.1's `net` output lists no host beyond the ones seen before photos loaded | R-CO-3 breach: stop and report to security-engineer |

## 3. End of run (mandatory, condition G, in this order)

1. In the app: Account menu › **Log out…** › confirm (C2.9).
2. `./scripts/live-c2-check.sh endcheck` (host), plus the user's `sudo btrfs subvolume list -s /var/home | wc -l`:
   snapshot counts equal to preflight (E2); all four keychain entries 0 bytes; `cache dir: absent`;
   `core dumps of messages-native: 0`; E1 shows zram only, or disk swap waived (E1W). A failed E1/endcheck is **E-FAIL**, even if the
   app logout succeeded. Continue all cleanup steps.
3. `./scripts/live-c2-check.sh cleanup` (removes the trace).
4. On the phone: Messages › Device pairing: this computer is gone (C2.10). If it is still listed, remove it there.
5. The user revokes the private-browser Google session used to copy the cookies in Google Account › Security.
   This is after app logout; revocation ends that browser session. Do not sign out an unrelated session.
6. The user restores their own web session: click **Use here** in their Messages for web (or re-open it).
7. Forget the markers.

**Fallback if step 2 fails:** record E-FAIL, still finish app logout, phone-device removal, keychain/cache
cleanup, and private-browser cookie revocation. Use the commands below for residual app entries, then rerun
`endcheck`. A continuing E1 failure is not cleared by deleting app data; postpone further testing.

```sh
accounts=$(./bin/c2-keychain accounts) || exit 1  # exact bound and legacy names; fails if binding unavailable
while IFS= read -r account; do
  secret-tool clear service dev.messagesnative.app username "$account"
done <<< "$accounts"
rm -rf -- "${XDG_CACHE_HOME:-$HOME/.cache}/messages-native"
```

A failed step 2 is still recorded as **C2.9 FAIL**, even when the fallback cleans up.

## 4. Report (to chief-of-staff and security-engineer)

One line per check: `C2.n PASS|FAIL: <redacted evidence>`, for example
`C2.1 PASS: 0 internet sockets before Connect, 14 after` or `C2.9 PASS: keychain 0/0/0/0 bytes, cache.db absent`.
Include the line "no full-disk encryption: E waived under E1–E2; disk swap waived by the user on 2026-12-05 (E1W)" (E3), and the E2 counts before and after.
If E1 or endcheck fails, report **E-FAIL** and all cleanup results; do not describe the run as clean.
Answer the #13 question explicitly (C2.7) to go-core-engineer.

## 5. What the user needs ready

1. The Android phone (throwaway preferred; daily driver only under §0.1), charged, online, with Google Messages as the default SMS app and its Google account signed in.
2. A safe target: the phone's own number (note to self), or one person who agreed to receive test texts.
3. About 20 minutes, a private browser window for copying the `config` request as cURL, and the phone in hand to tap the matching emoji. Paste the request only into the app; never send it to an agent.
4. If using the daily driver: accept §0.1's risk statement, pause backups, and keep the computer awake (no suspend or hibernate).

## 6. Guided prompts (send one at a time after the reviewed M2 build gate passes)

The operator sends these through the chief-of-staff and Personal assistant. Never ask the user to paste a
cookie, cURL request, phone number, message, or screenshot into chat. Wait for a short **done / failed**
answer before the next prompt; record counts and yes/no results only.

1. **Start:** “The reviewed build, zram-only E1 gate, and preflight passed. Please keep your phone online and your backups paused;
   do not suspend or hibernate the computer. Open the app. Tell me when you see **Connect your phone**.
   Do not paste anything into chat.”
2. **Consent and pairing:** “I will rerun the E1 swap check immediately before any private-browser sign-in.
   Once it passes, read the app’s consent screen and choose **I understand, continue**. Follow its
   private-window instructions, then paste the copied `config` request as cURL **only into the app’s masked
   field** and click **Connect**. Close the private window without signing out, and clear any clipboard-manager
   history. Do not send the request or cookies to anyone. Tell me only whether the phone shows an emoji.”
3. **Emoji:** “On the phone, tap the emoji that matches the app. Tell me only whether the app reaches
   **Connected**. Do not send a screenshot.”
4. **Messages:** “Open the agreed note-to-self or consenting test thread. Tell me whether older history
   loads. Send the test marker shown locally in the operator terminal in the app, then reply from the phone
   with the second local marker.
   Tell me whether each appears once; do not send names, numbers, or message text here.”
5. **Crash test:** “I will tell you when to send the final local test marker, then stop and restart the app during
   the send. Please tell me only whether the phone received it and whether the app shows Sent/Delivered or
   Unconfirmed afterward.”
6. **Cleanup:** “Choose **Log out…** in the app and confirm. I will check counts for the keychain and cache.
   On the phone, open Messages › Device pairing and tell me whether **Messages Native** is gone. If it remains,
   remove it there. After app logout, revoke **only the private-browser Google session used for this test**
   in Google Account › Security; do not sign out unrelated sessions. Restore your own Messages for web with
   **Use here** if needed. Tell me whether each cleanup step is done or failed, without sharing account data.”
