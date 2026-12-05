# Public v1 release readiness: release.yml audit

Ticket #38 · Audited on `main` at `8b456a7`, read-only: no dispatch, no tag, no release.
Updated for #40 (Linux-only v1).
Pipeline design and runbook: [`release.md`](release.md). This page lists only what stands
between that pipeline and a public v1.

**Decision (user, 2026-12-05, #40): v1 is Linux-only.** Public v1 is the Flatpak and the
tar.gz, with `SHA256SUMS` and Sigstore provenance. The macOS DMG is held until Developer ID
signing and notarization are set up, after v1. `release.yml` keeps the macOS jobs behind the
repository variable `RELEASE_MACOS`, off unless it is exactly `true`.

## What a tag push runs

| Job | Runs on | Needs | Output |
|---|---|---|---|
| `guard` | tag `v*.*.*` or manual on `main` | reads `vars.RELEASE_MACOS` once | refuses a bad version, a tag not reachable from `main`, or a `RELEASE_MACOS` other than unset, `false` or `true`; outputs `macos` |
| `verify` | after guard | nothing | the whole of `ci.yml` (gofmt, vet, check-rules, race tests, the release evidence fixture test, govulncheck, gitleaks) |
| `build-linux` → `package-flatpak` | `ubuntu-22.04` / `ubuntu-24.04` | nothing | `messages-native_<v>_linux_amd64.tar.gz`, `.flatpak` (same binary) |
| `build-macos` ×2 → `package-macos` | **skipped in v1** (`macos != 'true'`) | when on, on a tag: Environment `release-macos` (required reviewer); its six secrets | `messages-native_<v>_macos_universal.dmg` |
| `validate-linux` (`validate-macos` skipped in v1) | after packaging | nothing | archive contents, shared libraries, tar.gz and Flatpak install and window launch with the fake backend |
| `release-evidence` | `main` or tag; Linux validated, macOS validated only when on | OIDC `id-token: write`, `attestations: write` | `SHA256SUMS`, `provenance.json` with `"platforms": ["linux"]`, a Sigstore SLSA attestation per installer |
| `publish` | tag only, after `release-evidence` succeeded | `GITHUB_TOKEN` with `contents: write` | re-verifies exactly the two Linux files against the evidence and the platform list, then a **draft** release with `packaging/release-notes.md` plus `--generate-notes` |

Because a skipped job skips every job that depends on it, even indirectly, `release-evidence`
and `publish` carry explicit `!cancelled()` and `result` conditions. With macOS off they
require `validate-macos` to be **skipped**, so a macOS failure can never pass for "off".

Secrets: in v1 none. When macOS comes back, only `package-macos` reads them, from the
`release-macos` Environment: `MACOS_CERT_P12_BASE64`, `MACOS_CERT_PASSWORD`,
`MACOS_SIGN_IDENTITY` (Developer ID signing, hardened runtime) and `APPLE_API_KEY_P8_BASE64`,
`APPLE_API_KEY_ID`, `APPLE_API_ISSUER_ID` (notarization and stapling).

## What a public user gets in v1

- **Linux:** a Flatpak bundle (not GPG-signed; the first install pulls the runtime from
  Flathub) and a tar.gz. Neither needs signing.
- **macOS:** no installer. The README says macOS users can build from source until the signed
  release; the release notes no longer carry the ad-hoc Gatekeeper / `xattr` workaround.
- **Integrity:** `SHA256SUMS` and `provenance.json` attached to the release, and an attestation
  checked with `gh attestation verify <file> --repo <owner/repo>`. `publish` refuses to draft if
  the files or the platform list do not match the same run's evidence. Immutable releases are on.

## Gaps

### Must fix before v1

1. **Keep `RELEASE_MACOS` unset (or `false`)** in the repository variables until the signed
   macOS release. Check it in Settings › Secrets and variables › Actions before tagging.
2. **A green Linux-only dry run on `main`** (Actions › release › Run workflow on `main`):
   the macOS jobs skipped, `release-evidence` green with two subjects. It proves the path a
   tag takes up to `publish`, without a tag.

### After v1: the signed macOS release

These belong to the release that sets `RELEASE_MACOS=true`.

- **Apple Developer Program** (99 USD a year) and the six secrets in the `release-macos`
  Environment.
- **Fail on partial secrets.** `package-macos.sh` signs with Developer ID when the certificate
  is present but skips notarization silently when the API key is missing (and ignores an API
  key without a certificate). A signed but un-notarized app is still blocked by Gatekeeper. On
  a tag, require all six secrets.
- **Assess Gatekeeper in CI.** Add `spctl --assess --type open --context
  context:primary-signature` on the DMG and `xcrun stapler validate` to `validate-macos`, and
  record them in `macos-validation.json`.
- **Real-Mac launch before Publish.** `validate-macos` records `guiLaunch:
  not-tested-hosted-NSGL`: no job opens the app on macOS. Download the drafted DMG on a real
  Mac, open it and reach the pairing screen before clicking Publish.
- **Release notes:** `packaging/release-notes.md` is static. Remove "No macOS build in this
  release" and the Linux-only intro sentence, and add the macOS install section back, without
  any Gatekeeper workaround.

### Nice to have

- **Linux arm64.** Not built. Free hosted arm64 runners exist once the repository is public:
  one matrix line in `build-linux` and `package-flatpak`.
- **Verification without the GitHub CLI.** `gh attestation verify` needs `gh` signed in.
  Document the offline alternative (download the attestation bundle and verify it with
  `cosign verify-blob-attestation`), or sign `SHA256SUMS`.
- **Flatpak signing and Flathub.** The single-file bundle has no GPG signature and no updates.
  A Flathub listing (built from source) would give both.
- **Reproducible Flatpak.** Only the tar.gz is reproducible today; the Flatpak relies on the
  checksums and the attestation.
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
