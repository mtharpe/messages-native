# Linux real-GPU rebench plan (#25)

**Status:** method draft only; no benchmark has been run. The candidate must be a clean, full-SHA checkout of `main` after the relevant security/release changes. At drafting time, remote `main` is `518fec58788581f3315d32826094fe222da2feb2`; the shared local checkout is dirty and behind it, so it is not a valid candidate tree.

## Accepted gates

- Settled PSS after load: at most **153,600 kB** (150 MiB).
- PSS after **600 seconds idle**: at most **143,360 kB** (140 MiB).
- First paint from process start over the seeded cache: at most **1,000 ms**.
- **120 MiB idle is a stretch goal**, not a release gate.

The 2026-11-29 real-GPU medians of 144 MiB loaded / 137 MiB idle are from an older, uncommitted tree. They are historical context, not evidence that the current candidate passes. That run used 4,000 wheel events per direction, so it is not a like-for-like regression baseline for the 1,000-event scenario below.

## Candidate scenario

Use the real logged-in Linux desktop display (`BENCH_DISPLAY=current`), never Xvfb/software GL for the release gate. Pin and record the full candidate commit SHA after the tree is clean.

From the clean candidate checkout, pin the output directory to its full commit SHA and export the scenario values explicitly:

```sh
candidate_sha=$(git rev-parse HEAD)
export BENCH_DISPLAY=current
export BENCH_RUNS=3
export BENCH_IDLE_SECS=600
export BENCH_CONVS=200
export BENCH_MESSAGES=2000
export BENCH_THREADS=10
export BENCH_SCROLL=1000
export BENCH_OUT="bench-results/linux-gpu-${candidate_sha}"
```

The cache is synthetic: 200 conversations × 2,000 messages, encrypted in a throwaway directory. The UI opens 10 threads. `BENCH_SCROLL=1000` means 1,000 wheel events up and then 1,000 down on the current thread. Paint is measured from process start until the window screenshot passes the existing color-count heuristic; this is a fresh process over a seeded cache, not a cold file-cache measurement.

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

For every run, record the candidate SHA, date, OS/kernel, session/display type, GPU model, Mesa/driver and OpenGL renderer. Require a hardware DRI render node and a hardware renderer from `glxinfo -B`; reject `llvmpipe`/`softpipe`, Xvfb or any run where hardware DRI cannot be verified. The previous comparison environment was AMD Radeon RX 9070 / Mesa `radeonsi`, Wayland with the app on XWayland; record the actual environment again rather than assuming it is unchanged.

## Scoring and artifact handling

Require exactly three successful rows in `results.tsv`. Score medians from the raw columns (kB unless noted): column 3 `paint_ms` ≤ 1,000; column 6 `load_settled` ≤ 153,600; column 7 `idle` ≤ 143,360 after 600 seconds. Column 5 `load_peak` is diagnostic, not the settled-load gate. A failed/incomplete run produces no pass/fail verdict; preserve `run<N>.stderr` and state the failure.

Apply the >10% regression rule only against a prior valid row with the same GPU/driver, display mode, cache/thread/scroll scenario and measurement definitions: candidate median > 1.10 × baseline median fails. If there is no comparable 1,000-scroll row, report the regression comparator as unavailable and establish a baseline; do not use the older 4,000-scroll row to claim a regression pass. The absolute 150/140/1,000 gates still apply.

Keep the artifact under `bench-results/linux-gpu-<full-commit-sha>/` (gitignored): `results.tsv`, `report.txt`, per-run stderr, and the existing synthetic screenshots. Add a curated `environment.txt` containing only the commit, GPU/driver/renderer, display/session and tool versions. The summary should contain only counts and measurements (three runs, scenario counts, medians, gates, verdict, environment and caveats); no real message data, credentials, cookies, phone data or user screenshots.

The current `report.txt` helper does not fail on exceeded gates. Its summary also still labels window-mapped time as the first-paint target and prints the idle target as 120 MiB. Until that wording is corrected, use the raw TSV columns above as the only acceptance evidence and do not present the current summary labels as authoritative.

**Benchmark invocation remains blocked:** artifact-only mode is implemented, but a trusted prebuilt binary for the exact candidate and explicit local-GUI approval are still required. The script defaults to its source-build path when `BENCH_ARTIFACT_ONLY` is unset or `0`; never use the plain invocation without first setting `BENCH_ARTIFACT_ONLY=1` and passing `--verify-artifact`:

```sh
# Only after the user's separate local-GUI approval and a successful --verify-artifact preflight:
BENCH_ARTIFACT_ONLY=1 \
BENCH_BIN="$BENCH_BIN" \
BENCH_CANDIDATE_SHA="$BENCH_CANDIDATE_SHA" \
BENCH_BIN_SHA256="$BENCH_BIN_SHA256" \
./scripts/bench-memory.sh
```

The verified artifact-only invocation uses the scenario variables above, creates no host build, and runs the binary only after the user's approval. No benchmark has been run as part of this prerequisite integration.

## Remote feasibility and local exception

No representative remote GPU path is available through the current access. The Fly MCP grant exposes only `mcp-` Sprites; the named `messages-native` Sprite is denied with `access denied: sprite name must start with 'mcp-'`. The only visible Sprite, `mcp-tharpe-core`, has no repository, `/dev/dri`, or display and is not a GPU benchmark target. Do not work around the grant with the Fly CLI. GitHub CI uses `ubuntu-24.04` with Xvfb for Linux, not a real GPU. GitHub's Linux GPU larger runner requires an organization or enterprise on Team/Enterprise Cloud; this repository belongs to a personal account, so it is unavailable as configured.

**Local GUI exception request for Personal assistant:** approve one real-GPU measurement on the logged-in Linux desktop only after a trusted prebuilt `membench` binary for the exact candidate SHA is available. Artifact-only mode now avoids source builds when `BENCH_ARTIFACT_ONLY=1`, the required binary and trusted digest are supplied, and `--verify-artifact` passes. The script still builds source by default, so never run the plain default mode on the host. Before any approved run, run `free -m` and stop if `MemAvailable` is below 2,560 MiB; verify the hardware DRI node and renderer; use the explicit 3-run/600-second settings above; save only the specified synthetic artifact; do not alter swap or use live data. Do not use the stale local `bin/membench` (dated 2026-11-29); a matching trusted prebuilt candidate binary and separate user approval are still outstanding.

Static checks performed before the artifact workflow was added: fetched the committed `scripts/bench-memory.sh` from `main` at `518fec58788581f3315d32826094fe222da2feb2` (blob SHA `cea079ff2b7894f1ba8458517bd3eb0ffad0177b`), copied it to a temporary path on the authorized `mcp-tharpe-core` Sprite, and ran `bash -n`; it passed. ShellCheck is unavailable on that Sprite. A synthetic three-row TSV fixture returned medians of 900 ms paint, 151,000 kB settled load and 143,000 kB idle; the documented gates passed. Temporary files were removed. These checks ran on an alternate Sprite, not the named `messages-native` Sprite, which the Fly MCP grant still denies; no app benchmark or GPU run was executed. Those earlier checks made no source build, full test suite, host GPU benchmark, QA Bot, live phone/data run, swap change, workflow change, tag or release.
