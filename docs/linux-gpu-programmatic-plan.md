# Linux GPU programmatic viewport benchmark (#25)

**Status:** benchmark-only method under implementation review; no local GPU measurement or result exists for it. This method is `programmatic-viewport-v1`. It does not use xdotool input and never switches automatically to the retained `mouse-viewport-v2` diagnostic method.

## Workload and proof

The trusted `membench` binary seeds a private encrypted cache with exactly 200 synthetic conversations and 2,000 messages each. The script measures first paint from process start until both its synthetic-window screenshot heuristic and a completed first-list-row frame pass. Only then does it signal the programmatic driver.

The driver selects `bench-conv-000` through `009` once each through the real Fyne list callback, on the UI goroutine. Each selection waits for a loaded newest-side frame, then the existing proof confirms the expected thread ID and a viewport-intersecting synthetic message in a completed frame. In thread `009`, it scrolls by at most one quarter of the thread viewport per step. Each step waits for a completed capture; several steps may stay within one tall message, so a bounded stall wait allows page loads before failing. A benchmark-only gate arms at most one real backend page request per deliberate scroll step, preventing several unseen page loads while the viewport sits at an edge. If replacing the oldest RAM slice makes the viewport skip ordinals on the return, the driver aligns to its last visible synthetic ordinal and renders the gap before continuing. The release UI paging path is unchanged. Calls are bounded but never count as traversal proof.

The retained proof state machine requires at least 1,000 distinct viewport-visible synthetic message ordinals toward older history and at least 1,000 back toward newer, an older endpoint at least 1,000 past the start, a newest-side return, coherent unique gap-free 1–200-message RAM windows and observed 50-message page steps in both directions. An incomplete run emits no acceptance row. The observer stops before settled-load and 600-second idle sampling.

## Future local invocation

Only after exact-diff reviews, exact-main CI, a newly built trusted binary for the new signed source SHA, RAM/DRI preflights and fresh user approval:

```sh
candidate_sha=$(git rev-parse HEAD)
attempt_id=$(date -u +%Y%m%dT%H%M%SZ)
export BENCH_DRIVER=programmatic
export BENCH_DISPLAY=current
export BENCH_ARTIFACT_ONLY=1
export BENCH_RUNS=3 BENCH_IDLE_SECS=600
export BENCH_CONVS=200 BENCH_MESSAGES=2000 BENCH_THREADS=10
export BENCH_OUT="bench-results/linux-programmatic-${candidate_sha}-${attempt_id}"
export BENCH_BIN='/absolute/path/to/trusted/new/membench'
export BENCH_CANDIDATE_SHA="$candidate_sha"
export BENCH_BIN_SHA256='<digest from the trusted build record>'
./scripts/bench-memory.sh --verify-artifact
./scripts/bench-memory.sh
```

Do not set `BENCH_SCROLL` or `BENCH_CLICK_DIAGNOSTIC` for this mode. A clean exact-main checkout and a fresh gitignored mode-0700 attempt directory are required. The script never builds source on the host. Hardware `glxinfo` and a render fd in the measured process are required; software GL produces no acceptance row.

Each of three successful runs writes a private mode-0600 count/ordinal proof and one raw TSV row only after proof, settled load and 600 seconds idle. Score the raw medians: first paint ≤1,000 ms, settled PSS ≤153,600 kB and idle PSS ≤143,360 kB. Peak is diagnostic. Report `comparator_unavailable` until a valid prior `programmatic-viewport-v1` run exists on the same environment and pacing; mouse-v2 and the historical 144/137 MiB result are not comparators. An over-limit instrumented reading needs observer-overhead attribution before assigning the excess to the production app.

The non-GPU Sprite/Xvfb fixture runs with `scripts/sprite.sh run 'bash scripts/bench-memory-programmatic-xvfb-test.sh'`. It launches the real synthetic `membench` process and checks its viewport proof. For screenshots it uses installed read-only X11 tools or downloads and extracts the official `x11-apps` package into its private temporary directory without installing a system package. The isolated Xvfb display contains only synthetic content. Private screenshots are removed with the fixture unless `BENCH_FIXTURE_KEEP=1`; an unavailable screenshot tool fails the fixture before the binary runs. This is not a hardware result. No real phone, cookies, swap change, tag or release belongs to this method.
