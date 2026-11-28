## What this is

Messages Native is a native (not Electron) desktop client for Google Messages on Linux and macOS. You pair it with the Google Messages app on your phone by scanning a QR code. The phone stays the SMS/RCS endpoint. It is **not affiliated with Google** and uses none of Google's branding.

Messages are cached on disk in an encrypted file; the key and your session live only in your OS keychain. Nothing is sent over the network until you click **Connect** on the pairing screen. See the README for the full privacy notes.

## Install

**Linux, Flatpak** (sandboxed, recommended):

```sh
flatpak install --user ./messages-native_@VERSION@_linux_amd64.flatpak
flatpak run dev.messagesnative.app
```

You need a Secret Service keyring (GNOME Keyring or KWallet) running. Without one the app does not save your session and asks you to pair again on every launch.

**Linux, tar.gz** (any distro with the usual GL and X11 or Wayland libraries): unpack it and run `./messages-native`.

**macOS 13 or later** (Apple silicon and Intel): open `messages-native_@VERSION@_macos_universal.dmg` and drag the app to Applications. The app is only **ad-hoc signed**, not notarized, so macOS blocks the first launch. Check the download first (see below), then open System Settings > Privacy & Security and choose **Open Anyway** next to the message about "Messages Native". You can also run `xattr -dr com.apple.quarantine "/Applications/Messages Native.app"`, but only after verifying the download, because that removes Gatekeeper's check.

## Verify your download

```sh
sha256sum -c SHA256SUMS --ignore-missing        # macOS: shasum -a 256 -c SHA256SUMS
gh attestation verify <file> --repo @REPO@
```

The attestation proves the file was built by this repository's release workflow from tag `@TAG@`. The Flatpak bundle is not GPG-signed; the checksum and the attestation are its integrity check.

## Known limits

- Linux arm64 is not built yet.
- The app has not had a full end-to-end run against a real phone on every platform. Treat it as experimental and keep your phone's Messages app as your main client.
- Out of scope for this version: attachments and media, new conversations, search, notifications, group management, packaging beyond the files listed above.
- Google can change its unofficial protocol without notice, which would break the app until it is updated.
