# Public v1 release readiness: release.yml audit

Ticket #38 · Audited on `main` at `8b456a7`, read-only: no dispatch, no tag, no release.
Pipeline design and runbook: [`release.md`](release.md). This page lists only what stands
between that pipeline and a public v1.

## What a tag push runs

| Job | Runs on | Needs | Output |
|---|---|---|---|
| `guard` | tag `v*.*.*` or manual on `main` | nothing | refuses a bad version or a tag not reachable from `main` |
| `verify` | after guard | nothing | the whole of `ci.yml` (gofmt, vet, check-rules, race tests, govulncheck, gitleaks) |
| `build-linux` → `package-flatpak` | `ubuntu-22.04` / `ubuntu-24.04` | nothing | `messages-native_<v>_linux_amd64.tar.gz`, `.flatpak` (same binary) |
| `build-macos` ×2 → `package-macos` | `macos-15`, `macos-15-intel` | **tag only:** Environment `release-macos` (required reviewer, so the run waits for an approval); its six secrets are all optional | `messages-native_<v>_macos_universal.dmg` |
| `validate-linux`, `validate-macos` | after packaging | nothing | install and launch checks (Linux with the fake backend); macOS mount, copy, architectures, min OS, signature integrity |
| `release-evidence` | `main` or tag | OIDC `id-token: write`, `attestations: write` | `SHA256SUMS`, `provenance.json`, a Sigstore SLSA attestation per installer |
| `publish` | tag only | `GITHUB_TOKEN` with `contents: write` | re-verifies the files against the evidence, then a **draft** release with the notes from `packaging/release-notes.md` plus `--generate-notes` |

Secrets: only `package-macos` reads any, from the `release-macos` Environment:
`MACOS_CERT_P12_BASE64`, `MACOS_CERT_PASSWORD`, `MACOS_SIGN_IDENTITY` (Developer ID signing,
hardened runtime) and `APPLE_API_KEY_P8_BASE64`, `APPLE_API_KEY_ID`, `APPLE_API_ISSUER_ID`
(notarization and stapling). None exist today, so a tag produces an **ad-hoc signed** DMG.

## What a public user gets today

- **Linux:** a Flatpak bundle (not GPG-signed; the first install pulls the runtime from
  Flathub) and a tar.gz. Both work without any signing.
- **macOS:** an ad-hoc signed, un-notarized app. Gatekeeper blocks the first open. The release
  notes give the workaround: verify the download, then System Settings › Privacy & Security ›
  **Open Anyway**, or `xattr -dr com.apple.quarantine "/Applications/Messages Native.app"`
  after verifying. That is correct for ad-hoc builds and must change if signing is turned on.
- **Integrity:** `SHA256SUMS` and `provenance.json` attached to the release, and an attestation
  checked with `gh attestation verify <file> --repo <owner/repo>`. `publish` refuses to draft if
  the files do not match the same run's evidence. Immutable releases are on.

## Gaps

### Must fix before v1

1. **Decide the macOS signing mode for a public release.** The user chose ad-hoc on
   2026-11-28, and [`release.md`](release.md) calls it "fine for early testers, poor for anyone
   else". Either re-confirm ad-hoc for v1 (the notes already carry the Gatekeeper caveat), or
   enrol in the Apple Developer Program (99 USD a year) and add the six secrets to the
   `release-macos` Environment. This is a user decision.
2. **Real-Mac launch before Publish.** `validate-macos` records `guiLaunch:
   not-tested-hosted-NSGL` and `gatekeeper: not-assessed`: no job ever opens the app on macOS.
   Add a runbook step: download the drafted DMG on a real Mac, install it, open it through the
   Gatekeeper prompt, and reach the pairing screen, before clicking Publish.
3. *Only if signing is turned on (option 2 of item 1):*
   - **Fail on partial secrets.** `package-macos.sh` signs with Developer ID when the
     certificate is present but skips notarization silently when the API key is missing (and
     ignores an API key without a certificate). A signed but un-notarized app is still blocked
     by Gatekeeper. On a tag, require all six secrets or none.
   - **Assess Gatekeeper in CI.** Add `spctl --assess --type open --context
     context:primary-signature` on the DMG and `xcrun stapler validate` to `validate-macos`,
     and record them in `macos-validation.json`.
   - **Make the macOS paragraph of the notes match the mode.** `packaging/release-notes.md` is
     static and says "only ad-hoc signed"; drop the Open Anyway / `xattr` text for a notarized
     build.

### Nice to have

- **Linux arm64.** Not built. Free hosted arm64 runners exist once the repository is public:
  one matrix line in `build-linux` and `package-flatpak`.
- **Verification without the GitHub CLI.** `gh attestation verify` needs `gh` signed in.
  Document the offline alternative (download the attestation bundle and verify it with
  `cosign verify-blob-attestation`), or sign `SHA256SUMS`.
- **Flatpak signing and Flathub.** The single-file bundle has no GPG signature and no updates.
  A Flathub listing (built from source) would give both.
- **Reproducible Flatpak and DMG.** Only the tar.gz is reproducible today; the other two rely
  on the checksums and the attestation.
- **Remove the stale `preview.New` guard** in `guard`. `internal/ui/window.go` no longer uses
  the demo backend, so it can no longer fire.
- **Read the generated notes.** `--generate-notes` appends GitHub's changelog under the hand-written
  notes. The person who publishes the draft checks it with
  [`release-review-checklist.md`](release-review-checklist.md), as for every release.
- **Contributor docs.** [`live-test-runbook.md`](live-test-runbook.md) and the benchmark plans
  still assume the maintainers' Sprite; they are not user-facing, and
  [`sprite-dev.md`](sprite-dev.md) now says the tooling is optional.

## Outside this audit

The notes still say the app has not had a full end-to-end run against a real phone on every
platform. Whether v1 needs that run first is a QA and product call, not a pipeline gap.
