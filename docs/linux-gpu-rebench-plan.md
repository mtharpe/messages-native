# Linux real-GPU rebench plan (#25)

**Status:** observable workload implementation under review; no measurement under this method has been run. The candidate must be a clean, full-SHA checkout of `main` after the relevant security/release changes. The shared local checkout is dirty and is not a valid candidate tree.

## Accepted gates

- Settled PSS after load: at most **153,600 kB** (150 MiB).
- PSS after **600 seconds idle**: at most **143,360 kB** (140 MiB).
- First paint from process start over the seeded cache: at most **1,000 ms**.
- **120 MiB idle is a stretch goal**, not a release gate.

The 2026-11-29 real-GPU medians of 144 MiB loaded / 137 MiB idle are from an older, uncommitted tree and a different workload. They are historical context, not a same-method regression baseline. The later 0a7 attempt produced zero rows and no performance verdict.

## Candidate scenario

Use the real logged-in Linux desktop display (`BENCH_DISPLAY=current`), never Xvfb/software GL for the release gate. Pin and record the full candidate commit SHA after the tree is clean.

From the clean candidate checkout, pin the output directory to its full commit SHA and export the scenario values explicitly:

```sh
candidate_sha=$(git rev-parse HEAD)
attempt_id=$(date -u +%Y%m%dT%H%M%SZ)
export BENCH_DISPLAY=current
export BENCH_DRIVER=mouse
export BENCH_RUNS=3
export BENCH_IDLE_SECS=600
export BENCH_CONVS=200
export BENCH_MESSAGES=2000
export BENCH_THREADS=10
export BENCH_SCROLL=4000
export BENCH_OUT="bench-results/linux-gpu-${candidate_sha}-${attempt_id}"
```

The cache is synthetic: 200 conversations × 2,000 messages, encrypted in a throwaway directory. The driver must open `bench-conv-000` through `009` in order and observe each expected thread with at least one rendered message inside the viewport. In `009`, it must then observe at least 1,000 **distinct viewport-visible message ordinals** toward older history, a page-window shift and an endpoint at least 1,000 past the start; then at least 1,000 distinct ordinals back toward the starting newest range, with a return page-window shift. Each completed frame must place every visible ordinal inside a coherent 1–200-message synthetic RAM window; consecutive page windows must overlap and move in the phase direction. A 50-message initial page is valid under ADR §11.7's *at most* 200-message RAM cap. `BENCH_SCROLL` is only a maximum number of wheel controls in each direction. A partial burst, skipped thread, endpoint jump or timeout fails the run. Paint is measured from process start until both the screenshot heuristic and a completed synthetic list frame pass; this is a fresh process over a seeded cache, not a cold file-cache measurement.

The benchmark-only parser checks each in-memory window ID for a unique, gap-free oldest-to-newest sequence. Paging additionally requires an observed oldest-bound advance of at least one 50-message page toward older history and a newest-bound decrease of at least one page on return; gradual endpoint drift does not count. It writes only ordinals and counts to the private proof file.

Method `mouse-viewport-v2` sends guarded 10-wheel-control bursts at 15 ms spacing. It asks the benchmark-only observer for a completed canvas capture after each burst and waits for a higher distinct-ordinal count before the next burst. The observer polls the small private control file every 100 ms but skips canvas capture when no proof request is pending; it also stops before settled-load and idle samples. This pacing and instrumentation define a new baseline. If a future load reading exceeds the limit, quantify observer overhead before attributing that excess to the production app.

## Prebuilt artifact prerequisite

The script now has an artifact-only mode, and `scripts/bench-memory-artifact-test.sh` checks that mode without running a benchmark. A future rebench must use a `membench` binary built by an authorized CI/Sprite job from the exact candidate SHA. Do not run `go build` on the desktop. Obtain the binary's SHA-256 from the trusted build record; do not calculate a digest and treat that alone as provenance.

For the `bench-linux-artifact` Actions workflow, use the binary SHA-256 in that workflow run's GitHub Actions **Summary** as the trusted expected digest. First confirm the Summary's source commit and run ID match the run that produced the downloaded artifact. The bundled `build-record.txt` and `SHA256SUMS` help identify the file and detect transfer corruption, but they are downloaded with the binary and are not independent provenance.

After downloading and extracting the Actions artifact, restore the executable bit: `upload-artifact` downloads files with mode `0644`. Set `BENCH_BIN` to the extracted binary, confirm it is a regular non-symlink file, then run `chmod 700 "$BENCH_BIN"` before the artifact preflight. This changes permissions only; it does not change the bytes or SHA-256.

In the clean candidate checkout, set the artifact identity and verify it before any GUI run:

```sh
candidate_sha=$(git rev-parse HEAD)
export BENCH_ARTIFACT_ONLY=1
export BENCH_BIN='/absolute/path/to/prebuilt/membench'
export BENCH_CANDIDATE_SHA="$candidate_sha"
export BENCH_BIN_SHA256='<64 lowercase hex from the trusted build record>'
if [ -f "$BENCH_BIN" ] && [ ! -L "$BENCH_BIN" ]; then
  chmod 700 "$BENCH_BIN" && ./scripts/bench-memory.sh --verify-artifact
else
  echo 'BENCH_BIN must be a regular, non-symlink file' >&2
  false
fi
```

The preflight checks that `HEAD` and `refs/heads/main` both equal `BENCH_CANDIDATE_SHA`, the checkout is clean, the binary digest matches, and Go VCS metadata reports the same unmodified revision. It copies the verified binary to a private temporary directory and does not execute it. Do not replace the trusted digest placeholder with an unverified local value.

For every run, record the candidate SHA, date, OS/kernel, session/display type, GPU model, Mesa/driver and OpenGL renderer. Require a hardware DRI render node and a hardware renderer from `glxinfo -B`; reject `llvmpipe`/`softpipe`, Xvfb or any run where hardware DRI cannot be verified. The driver must also observe an open `/dev/dri/renderD*` character-device fd in the measured `membench` PID after first paint and again after traversal, before a TSV row can score. The previous comparison environment was AMD Radeon RX 9070 / Mesa `radeonsi`, Wayland with the app on XWayland; record the actual environment again rather than assuming it is unchanged.

## Scoring and artifact handling

Require exactly three successful rows in `results.tsv` with three matching private `run<N>-proof.txt` files. Each row is emitted only after the viewport proof, settled-load sample and at least 600 seconds without input. Score medians from the raw columns (kB unless noted): column 3 `paint_ms` ≤ 1,000; column 6 `load_settled` ≤ 153,600; column 7 `idle` ≤ 143,360. Column 5 `load_peak` is diagnostic. A failed/incomplete run produces no acceptance row or performance verdict; preserve private diagnostics and state the failure.

Apply the >10% regression rule only against a prior valid row with the same proof rules, message coverage, pacing, seed, feature flags, GPU/driver/display and measurement definitions. No predecessor currently qualifies. Report `comparator_unavailable` and establish this method's baseline; do not claim a regression pass. The absolute 150/140/1,000 gates still apply.

Keep each attempt under a fresh `bench-results/linux-gpu-<full-commit-sha>-<UTC-attempt-id>/` directory (gitignored, mode 0700): `results.tsv`, `report.txt`, mode-0600 per-run ordinal/count proofs, stderr, private pointer trace and synthetic window screenshots. The driver refuses a directory containing any previous artifact, preserving earlier rows on accidental reruns. Add a curated `environment.txt` containing only the commit, GPU/driver/renderer, display/session and tool versions. The summary should contain only counts and measurements (three runs, scenario counts, medians, gates, verdict, environment and caveats); no real message data, credentials, cookies, phone data or user-desktop screenshots.

The summary reports the raw medians and scores the absolute gates only after all three matching proofs pass. An exceeded target is a valid measured **fail**; absent proof means **no verdict**. The 120 MiB idle figure remains a stretch goal.

**Benchmark invocation remains blocked:** a trusted prebuilt binary for the exact candidate and fresh explicit local-GUI approval are required. The script rejects a source-build invocation:

```sh
# Only after the user's separate local-GUI approval and a successful --verify-artifact preflight:
BENCH_ARTIFACT_ONLY=1 \
BENCH_BIN="$BENCH_BIN" \
BENCH_CANDIDATE_SHA="$BENCH_CANDIDATE_SHA" \
BENCH_BIN_SHA256="$BENCH_BIN_SHA256" \
./scripts/bench-memory.sh
```

The verified artifact-only invocation uses the scenario variables above, creates no host build, and runs the binary only after the user's approval. No benchmark has been run as part of this implementation.

## Remote feasibility and local exception

No representative remote GPU path is available through the current access. The Fly MCP grant exposes only `mcp-` Sprites; the named `messages-native` Sprite is denied with `access denied: sprite name must start with 'mcp-'`. The only visible Sprite, `mcp-tharpe-core`, has no repository, `/dev/dri`, or display and is not a GPU benchmark target. Do not work around the grant with the Fly CLI. GitHub CI uses `ubuntu-24.04` with Xvfb for Linux, not a real GPU. GitHub's Linux GPU larger runner requires an organization or enterprise on Team/Enterprise Cloud; this repository belongs to a personal account, so it is unavailable as configured.

**Local GUI exception request for Personal assistant:** approve one real-GPU measurement on the logged-in Linux desktop only after the exact implementation has passed reviews and CI, and a trusted prebuilt `membench` binary for the exact candidate SHA is available. Before any approved run, run `free -m` and stop if `MemAvailable` is below 2,560 MiB; verify the hardware DRI node and renderer; use the explicit 3-run/600-second settings above; save only the specified synthetic artifact; do not alter swap or use live data. The earlier one-run authorization is consumed. Do not use the stale local `bin/membench` (dated 2026-11-29).

This method supersedes the earlier 1,000-wheel-event draft. Non-GPU proof fixtures and the full Sprite test gate precede independent code, security, measurement-owner and architect review. Only a reviewed exact-main artifact can enter a separately authorized local GPU attempt.
