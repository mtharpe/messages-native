# Messages Native: CI and release pipeline

Owner: DevOps · Tickets: #15 (CI), #17 (release) · Status: GitHub workflows active; CI and a non-publishing tagless release dry run passed on `d400b20`. No release tag has been created.
Requirements from the user: the CI host is GitHub Actions; **every build runs in GitHub Actions** (no local release builds); installers are downloaded from **GitHub Releases**.
Security rules followed: `docs/security.md` R-SC-1 to R-SC-4, R-CO-3 (the app contacts nothing else, so neither does the installer).

Before pushing, merging, or publishing a release, complete the [release review checklist](release-review-checklist.md), including its attribution checks.

What still stands between this pipeline and a public v1: [release-readiness.md](release-readiness.md).

## 1. Workflows

| File | Trigger | Does |
|---|---|---|
| `.github/workflows/ci.yml` | push to `main`, pull request, and called by the release | `test` on Ubuntu 24.04 and macOS 15 (gofmt, vet, forbidden-pattern grep, `go test -race` under xvfb on Linux, a release build), and `security` (`govulncheck`, `gitleaks` on the full history) |
| `.github/workflows/release.yml` | tag push `vX.Y.Z[-pre]`, or manual dry run on `main` | `guard` → `verify` (= ci.yml) → builds → installers → validation/evidence → tag-only `publish` |

**v1 is Linux-only (user decision, 2026-12-05, #40).** The macOS jobs stay in `release.yml` but run only when the repository variable `RELEASE_MACOS` is exactly `true`; unset or `false` means off, and any other value makes `guard` fail. `guard` reads the variable once and every later job follows its `macos` output, so a run cannot mix modes. With it off, no macOS job runs (and the `release-macos` Environment is never requested), the evidence and the draft release hold only the tar.gz and the Flatpak, and `provenance.json` records `"platforms": ["linux"]`. Turn it on only with the signed and notarized macOS release.

Release flow:

```
tag push vX.Y.Z (or manual workflow_dispatch on main only)
  guard -> verify (all CI gates)
    -> build/package Linux tar.gz + Flatpak -> validate contents, deps, install and window launch --+
    -> [RELEASE_MACOS=true only] build both macOS architectures -> package universal DMG -> validate ---+
                                                                                                     |
                       release-evidence (checksums + manifest + signed attestations) <---------------+
                         -> tag only: publish DRAFT GitHub Release with installers and evidence
                         -> manual run: retain installers and validation-evidence artifacts; stop
```

A manual run (Actions tab, "Run workflow") must select the `main` branch. It validates the installers, writes checksums and a run-bound provenance manifest, and creates GitHub build attestations for the exact installer files. The installers and a `validation-evidence` artifact are kept for 30 days; no tag or GitHub Release is created. Dispatching against another ref, including a tag, fails at `guard` before building; manual dispatches never receive the macOS signing environment or run `publish`.

## 2. Runner matrix (and why)

| Job | Runner | Reason |
|---|---|---|
| CI test, Linux | `ubuntu-24.04` | Fyne needs cgo and GL/X11/Wayland headers, so it builds on a native runner. xvfb gives the UI tests a display. |
| CI test, macOS | `macos-15` (arm64) | Xcode command line tools are present. |
| Release build, Linux | `ubuntu-22.04` | The oldest LTS image. A binary links against the glibc it was built with, so building on 22.04 (glibc 2.35) makes it run on newer distros too. A build on 24.04 would not start on Debian 12 or Ubuntu 22.04. |
| Release build, macOS | `macos-15` (arm64) and `macos-15-intel` (amd64) | Two native cgo builds (no cross-compiling), joined into one universal binary with `lipo`. |
| Flatpak packaging | `ubuntu-24.04` | Recent `flatpak-builder`. |
| Linux arm64 | **not in v1** | ADR says "best effort". The hosted arm64 runner is free only for public repositories; on a private one the job would wait for a runner that never comes. Adding it is one matrix line once the repo is public. |

Runner labels are pinned (no `-latest`), so an image migration never changes a release under us. Bumping them is a reviewed PR.

## 3. Supply-chain and least-privilege choices

- Only five first-party actions (`actions/checkout`, `setup-go`, `upload-artifact`, `download-artifact`, `attest-build-provenance`), each pinned to a full commit SHA with the tag in a comment. Tools (`govulncheck`, `gitleaks`) are run with `go run <module>@<pinned version>`, verified by the Go checksum database. No third-party release or signing action. The release is created with the `gh` CLI that is already on the runner.
- Workflow-level `permissions: {}`. Build and installer-validation jobs get only `contents: read`. `release-evidence` gets `contents: read`, `id-token: write` and `attestations: write` to create build attestations for the exact installer files; it cannot write repository contents or releases. **Only `publish` gets `contents: write`**, and it receives no attestation permissions.
- `persist-credentials: false` on every checkout. No `pull_request_target`. No secret is exposed to pull requests.
- Release builds use `cache: false` for the Go toolchain, so a cache written by a pull request cannot reach a release binary.
- Tag, version and ref names reach shell steps only through environment variables, never as `${{ }}` inside a script.
- The release builds with `-mod=readonly`, `-trimpath` and `-ldflags='-s -w'` (R-SC-1, R-SC-3), using the Go patch version in `.go-version` (one place; bump it when `govulncheck` reports a standard-library fix).
- `guard` refuses a tag whose commit is not reachable from `main`.
- The tar.gz is reproducible (sorted entries, fixed owner, mode and mtime from the commit date). The Flatpak and dmg are not: they pull the latest Flathub runtime, or run `hdiutil`, so they are covered by the checksums and attestation instead.
- Every installer wraps **the same binary** that CI built and tested (Flatpak and tar.gz share it; the .dmg joins the two macOS builds). Nothing is rebuilt at packaging time.
- Outputs from both tag runs and manual dry runs: `SHA256SUMS`, a `provenance.json` manifest with the exact commit, ref, workflow run, installer names and SHA-256 digests, and a signed SLSA build provenance attestation for each installer (Sigstore, through GitHub). The metadata and validation summaries are uploaded as `validation-evidence`; tag releases also include `SHA256SUMS` and `provenance.json`.
- Before draft creation, the publish job checks that its downloaded directory contains exactly the versioned installers of the run's platforms (two for Linux-only, three with macOS), verifies them against the same-run `SHA256SUMS`, and compares their actual digests with the provenance subjects and workflow identity.
- The release is created as a **draft**. A human reads the notes and clicks Publish. Turn on "Immutable releases" in the repository settings so a published release's assets and tag can never be replaced.
- Third parties reached at build time, all signature-checked by their tools: Ubuntu apt mirrors, the Flathub runtime (OSTree GPG), the Go module proxy and checksum database.

## 4. Installer formats

### Linux

| Option | For | Against |
|---|---|---|
| **Flatpak bundle** (recommended, drafted) | Sandboxed with an auditable permission list (network, display, GPU, FULL Secret Service access, meaning every item in the unlocked login collection, because go-keyring cannot use the per-app Secret portal (follow-up in docs/security.md); no filesystem access). Works on immutable distros such as the Fedora Atomic machine this is developed on. Same app on every distro. | Needs Flatpak and the Flathub runtime on the user's machine. A single-file bundle does not auto-update. Flathub listing is a separate, later task (it requires building from source). |
| **tar.gz** (drafted, always shipped) | Zero dependencies to produce, easy to verify, the fallback for anyone. Has the binary, the `.desktop` file, LICENSE, README. | Manual install; needs the GL and X11 libraries on the host. |
| .deb | Familiar on Debian and Ubuntu. | One more format to maintain. Easy to add with `dpkg-deb` on request. |
| AppImage | One file, no install. | Needs FUSE 2 on the host (missing on Fedora Atomic), no sandbox, no update story. |
| .rpm | Native on Fedora. | Same cost as .deb. |

Recommendation: **Flatpak + tar.gz for v1**; add .deb if Ubuntu users ask.

### macOS: .dmg

A universal (arm64 + x86_64) `Messages Native.app` in a `.dmg`, minimum **macOS 13**. The release uses Go 1.27, which requires macOS 13. The floor is one variable, `MACOS_MIN_VERSION` in `release.yml`; the packaging step refuses a binary that does not declare it. Supporting macOS 12 again means building releases with Go 1.26.x (a decision for the architect; macOS 12 has been out of Apple support since 2024).

| Signing mode | Cost | What the user sees |
|---|---|---|
| **Ad-hoc signature** (what the draft does by default) | Free | Apple silicon needs at least an ad-hoc signature to run, so the app launches, but Gatekeeper blocks it on first open ("cannot verify the developer"). On macOS 15 the user must open System Settings > Privacy & Security > "Open Anyway", or run `xattr -dr com.apple.quarantine "/Applications/Messages Native.app"`. First check the download (`sha256sum -c SHA256SUMS` or `shasum -a 256 -c`, and `gh attestation verify`), because removing the quarantine flag skips Gatekeeper's only check. Fine for early testers, poor for anyone else. |
| **Developer ID signed + notarized** (drafted, off until secrets exist) | Apple Developer Program, 99 USD per year | Opens normally. Required for a release meant for the public. |

Signing needs six values, stored as secrets of the GitHub Environment `release-macos` (not repository secrets): `MACOS_CERT_P12_BASE64`, `MACOS_CERT_PASSWORD`, `MACOS_SIGN_IDENTITY`, `APPLE_API_KEY_P8_BASE64`, `APPLE_API_KEY_ID`, `APPLE_API_ISSUER_ID`. Use an App Store Connect API key (revocable, scoped), not an Apple ID password. With no secrets, the same job falls back to ad-hoc signing, so nothing else changes.

A signed bundle also unlocks security finding F1 (`docs/security.md` §5): the darwin keychain backend can move to the Security framework so the item's ACL is bound to our signed binary. That is a separate ticket for the session owner.

## 5. Decisions taken and what is still open

Decided by the user (2026-11-28):
1. The repository is **public**, default branch `main`. DevOps does not create or push it; the user does.
2. ~~macOS ships **ad-hoc signed** for now.~~ Superseded on 2026-12-05 (#40): **v1 ships Linux only**, the Flatpak and the tar.gz with `SHA256SUMS` and Sigstore provenance. The macOS DMG is held until Developer ID signing and notarization are set up, after v1; then set `RELEASE_MACOS=true`. The signing path stays in `package-macos.sh`.
3. Linux ships **Flatpak + tar.gz** only, no .deb.
4. The app icon is a **generated placeholder** (`packaging/icons/dev.messagesnative.app.png`, a plain speech bubble). Replace the file when real artwork exists; nothing else changes.
5. The licence is **AGPL-3.0-only**.

The macOS minimum is **13**, as decided for Go 1.27 and stated in the README and ADR §10.5.

The GitHub remote and repository settings are active; their applied state and the
accepted gap in `main` protection are recorded below. The tagless release dry
run has completed, without creating a tag or GitHub Release.

### Repository settings applied (2026-11-28)

Default workflow token read-only; "require actions pinned to a full SHA" on; immutable releases on; Dependabot alerts and security updates on; tag ruleset `protect-release-tags` (v*, admin bypass); branch ruleset `protect-main-history` (no delete, no force-push); Environment `release-macos` (tag policy `v*.*.*`, required reviewer).

**Known, accepted gap:** `main` does not require status checks or pull requests, because the team and the owner push directly to `main`. A red CI does not block a push. Revisit (required checks `test (ubuntu-24.04)`, `test (macos-15)`, `security`) when the project moves to a pull-request flow.

## 6. Runbook

Cut a release only after the remaining release gates are satisfied:

```sh
git tag -s v0.1.0 -m "v0.1.0"        # or -a if you do not sign tags
git push origin v0.1.0
```

Then watch the `release` run. When it finishes, open the draft release, read the notes, download one installer and check it, then click **Publish**.

Verify a download:

```sh
sha256sum -c SHA256SUMS --ignore-missing
gh attestation verify messages-native_0.1.0_linux_amd64.tar.gz --repo <owner>/<repo>
flatpak install --user ./messages-native_0.1.0_linux_amd64.flatpak
```

Dry run: Actions, `release`, **Run workflow**, select the `main` branch. No tag or GitHub Release is created; GitHub stores the signed attestation records separately from the downloadable workflow artifacts.

The release workflow validates the exact artifacts after packaging and before either evidence generation or publication:

- Linux: the tarball must contain the expected files under one safe root directory, its binary must be executable with no unresolved shared libraries, and both the extracted tarball app and the Flatpak must install and display a window under Xvfb using the fake backend. The Flatpak smoke resolves and installs its declared Flathub runtime. No account, credentials, phone, or live session is used.
- macOS: the DMG must verify and mount, the app must copy into a temporary `Applications` directory, its binary must contain arm64 and x86_64 slices, its declared minimum OS must match `MACOS_MIN_VERSION`, and its code signature must pass integrity verification.
- Both validation jobs upload a JSON summary. `provenance.json` binds those summaries and the package hashes to the exact commit, ref, workflow, run ID and attempt. The `release-evidence` job also creates GitHub's signed build attestations, while holding no release-write permission.
- Hosted macOS GUI launch is intentionally reported as not tested: the hosted runner previously failed before measurements with an NSGL pixel-format/window-creation error. Gatekeeper acceptance and notarization are also not claimed for ad-hoc-signed dry runs. Public macOS launch still requires a physical Mac check, and normal Gatekeeper acceptance requires Developer ID signing and notarization.
- The Flatpak bundle and DMG are integrity-checked by their recorded hashes; because packaging uses the current Flathub runtime and `hdiutil`, their bytes are not claimed as reproducible. The tarball remains the reproducible package.
- The macOS validation job is capped at 15 hosted minutes per run (macOS minutes count at 10x on a private repository); Linux validation installs Flatpak tooling and its runtime. The workflow makes no application deployment and causes no service downtime.

**Rollback.**
- Before Publish (draft): delete the draft release and the tag (`gh release delete vX.Y.Z --cleanup-tag`). Nothing is public.
- After Publish: do not move or reuse the tag. Mark the release as pre-release or delete it (`gh release delete vX.Y.Z --cleanup-tag`, unless immutable releases blocks it), then ship `vX.Y.(Z+1)` from a fix. Users keep the Flatpak or dmg they have; nothing in the app phones home to update (R-CO-3), so a withdrawn release does not affect installed copies.
- Pipeline changes themselves are ordinary commits: revert the PR.

**Watch after the first release:** that the two Linux installers install and start on a clean machine (Fedora with Flatpak, and a distro using the tar.gz), that the keychain item is created (Secret Service in the Flatpak sandbox is the one most likely to need a permission tweak), and the size of each file.

## 7. Known risks and what is not verified yet

GitHub Actions CI and a non-publishing tagless release dry run passed on
`d400b20`. The dry run built and validated the Linux tarball and Flatpak and
the universal macOS DMG, then uploaded checksums, provenance, attestations and
validation evidence (#36). It did not create a tag or GitHub Release. The hosted
macOS runner did not validate GUI launch or Gatekeeper acceptance; physical-Mac
launch, notarization, #18 real-phone testing, #24 Mac benchmarks and the final
#25 memory check remain outside that result.
Since #40 (2026-12-05) a dry run with `RELEASE_MACOS` unset builds no macOS
asset; the `d400b20` result above predates that switch.

Costs: public repository, hosted runners, all free. Private repository: Linux minutes are 1x and macOS 10x of the plan's allowance; a release run uses about 40 macOS minutes.
