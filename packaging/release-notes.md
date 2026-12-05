## What this is

Messages Native is a native (not Electron) desktop client for Google Messages on Linux and macOS. It works with the Google Messages app on your Android phone: the phone stays the SMS/RCS endpoint, and this computer is a paired screen for it. It is **not affiliated with Google** and uses none of Google's branding.

## Pairing

You need your Android phone with Google Messages, and a desktop browser with developer tools.

1. On first launch the app explains what pairing involves. Read it, then choose **I understand, continue**.
2. In a private (incognito) browser window, sign in to messages.google.com with the Google account of your phone. In the developer tools' Network tab, copy the request named `config` **as cURL**, then close the private window without signing out.
3. Paste it into the app's masked field and click **Connect**. The app keeps only the Google sign-in cookies it needs and empties the clipboard.
4. The app shows an emoji. Tap the same emoji in Google Messages on your phone before the countdown ends.

**Those cookies open your whole Google account (Gmail, Drive, Photos), not only Messages.** They are stored only in your OS keychain and sent only to Google's Messages servers. Paste them only into this app's own field: nobody, including us, will ever ask you to send them anywhere else. Logging out of the app does not revoke them; to cut the app off, sign out that browser session in Google Account › Security › Your devices.

Each computer pairs separately, with its own paste.

## Using it

- **Use here.** Only one computer is active at a time. Once paired, the app always starts **paused**, showing the messages saved on this computer, and never connects by itself. Click **Use here** to make this computer the active one; the phone confirms, and whichever other computer or browser was active is paused. While paused you can read but not send.
- **Offline.** Without the network, the status bar shows "Offline, showing saved messages". Messages you write are queued and sent when the app reconnects.
- **Not confirmed.** If the app cannot tell whether a message reached your phone, the message is marked "Not confirmed. It may already have been sent, check your phone." **Resend** asks before sending it again, so you do not send it twice by mistake.
- **Memory only.** If the encrypted cache cannot be used (no keychain, or the cache could not be opened or was lost), a banner says "Messages are not saved on this device for this session." The app still works; nothing is written to disk.
- **Log out and Clear local cache** are in the **Account** menu. **Clear local cache** deletes the messages saved on this computer and keeps you paired; they download again from your phone. **Log out** unpairs this computer and deletes its saved messages. Both warn you first if queued messages would be lost.
- Contact photos appear on pinned conversations; the conversation list shows initials. Pins are kept on this computer only.

## Privacy

Messages are cached on disk in an encrypted file; the key and your session live only in your OS keychain. Without a keychain, the session is not saved and nothing is cached on disk. Nothing is sent over the network until you click **Connect** on the pairing screen, or **Use here** on a later launch. No telemetry, no crash reporting, no update check. See the README for the full privacy notes.

## Install

**Linux, Flatpak** (sandboxed, recommended):

```sh
flatpak install --user ./messages-native_@VERSION@_linux_amd64.flatpak
flatpak run dev.messagesnative.app
```

The first install also downloads the Flatpak runtime from Flathub. You need a Secret Service keyring (GNOME Keyring or KWallet) running. Without one the app does not save your session and asks you to pair again on every launch.

**Linux, tar.gz** (any distro with the usual GL and X11 or Wayland libraries): unpack it and run `./messages-native`.

**macOS 13 or later** (Apple silicon and Intel): open `messages-native_@VERSION@_macos_universal.dmg` and drag the app to Applications. The app is only **ad-hoc signed**, not notarized, so macOS blocks the first launch. Check the download first (see below), then open System Settings > Privacy & Security and choose **Open Anyway** next to the message about "Messages Native". You can also run `xattr -dr com.apple.quarantine "/Applications/Messages Native.app"`, but only after verifying the download, because that removes Gatekeeper's check.

## Verify your download

```sh
sha256sum -c SHA256SUMS --ignore-missing        # macOS: shasum -a 256 -c SHA256SUMS --ignore-missing
gh attestation verify <file> --repo @REPO@
```

The attestation proves the file was built by this repository's release workflow from tag `@TAG@`. `gh attestation verify` needs the GitHub CLI, signed in. The Flatpak bundle is not GPG-signed; the checksum and the attestation are its integrity check.

## Known limits

- Linux arm64 is not built yet.
- The app has not had a full end-to-end run against a real phone on every platform. Treat it as experimental and keep your phone's Messages app as your main client.
- Out of scope for this version: attachments and media, new conversations, search, notifications, group management, packaging beyond the files listed above.
- Revoking a computer stops its access to new messages; it does not erase the messages already saved on it.
- Google can change its unofficial protocol without notice, which would break the app until it is updated. Using an unofficial client may go against Google's terms of service.
