# Memory and cold-start benchmarks (ticket #16)

Owner: QA. Targets (ADR-001 section 0 and §11.7): at most 150 MB PSS under load,
at most 140 MB PSS after 10 minutes idle, first paint within 1 s from the cache.
The idle target was 120 MB until 2026-11-30, when the user kept colour emoji and
stock Fyne (#25); 120 MB idle is now a stretch goal that needs a Fyne patch.
Rows below dated before that keep the verdict against 120 MB they were written with.

The retained mouse method is specified in [linux-gpu-rebench-plan.md](linux-gpu-rebench-plan.md); the chosen next programmatic method is specified in [linux-gpu-programmatic-plan.md](linux-gpu-programmatic-plan.md). `make bench-memory` requires an explicit `BENCH_DRIVER`, a clean exact-main checkout, a trusted prebuilt artifact and separate approval for a real-GPU run. `make bench-memory-quick` runs non-GPU scoring fixtures; it does not produce a performance row. The historical measurements below used earlier workloads and do not score either new method.

## What is measured

- `tools/membench` fills the real encrypted cache (bbolt + AES-GCM) with 200
  conversations x 2,000 messages, then starts the real `ui.RunWith` over the
  real `app.Controller`, already paired to the fake Messenger. This is a warm
  start from the cache. App code is not modified.
- PSS comes from `/proc/<pid>/smaps_rollup` (also anonymous / file-backed split).
- Current load proof: open 10 exact synthetic threads, confirm each rendered
  viewport, then observe at least 1,000 distinct visible message ordinals
  in each direction in the last thread. Wheel controls are not counted as work.
- First paint = from `exec` until both the window screenshot colour heuristic
  and a completed synthetic list frame are observed.
- Median of 3 runs.
- Guard: the run emits a raw row only after all thread, traversal, settled
  load and 600-second idle proof passes. The harness refuses a directory not
  created by `membench seed`, because its fixed key could wipe a real cache.
- The polling loops (window search every 20 ms, ImageMagick capture every
  50 ms) use some CPU during the cold-start interval, so first-paint figures are
  an upper bound by a few ms.

## Results (Linux x86_64, Fedora 45 distrobox, Xvfb 1280x800x24, software GL)

| Measure | Full cache (200 x 2,000) | Tiny cache (3 x 50) | Target |
|---|---|---|---|
| Window mapped | 70 ms | 71 ms | n/a |
| First paint | 255 ms (runs: 627, 249, 255) | 253 ms | 1,000 ms: PASS |
| PSS 5 s after first paint | 179 MB | 148 MB | n/a |
| PSS peak under load | 247 MB | 172 MB | 150 MB: FAIL |
| PSS settled after load | 247 MB | 172 MB | 150 MB: FAIL |
| PSS after 10 min idle | 227 MB | 172 MB (30 s idle) | 120 MB: FAIL |
| of which anonymous (idle) | 150 MB | 98 MB | n/a |
| of which file-backed (idle) | 73 MB | 73 MB | n/a |
| `cache.db` on disk | 183 MB | 0 MB | 128 MB soft cap |

Run-to-run spread on PSS was under 3 %. The first run's 627 ms paint was an
outlier (cold disk and library cache).

## Where the memory goes (full cache, 8 s after start)

| Mapping | PSS |
|---|---|
| anonymous mappings | 75 MB |
| Go heap (`[heap]`) | 26 MB |
| the binary itself | 22 MB |
| `libLLVM` (Mesa llvmpipe) | 37 MB |
| `libgallium` (Mesa) | 13 MB |
| everything else | about 7 MB |

About 50 MB is the Mesa software rasteriser, which a real GPU driver does not load.

Idle PSS also includes shared memory (`Pss_Shmem`), reported in the script's
"of which" lines (1 MB in the small-cache runs, 24 MB in a run on a HEAD copy,
so it varies with the GL buffers).

The table above was measured on the working tree of 2026-11-28 about 23:30,
before the click regression below appeared. A rerun on a copy of commit d7bc634
(HEAD) gave 246 MB loaded and idle PSS and 197 ms first paint, in line with it.

## Rerun after the owners' fixes (working tree 2026-11-29, 1 run, 30 s idle)

The UI click bug below was fixed, so the benchmark runs again on the tree with
the uncommitted cache and UI memory fixes (single run, so indicative only).

| Measure | Before fixes | After fixes | Target |
|---|---|---|---|
| First paint | 255 ms | 175 ms | 1,000 ms |
| PSS 5 s after first paint | 179 MB | 142 MB | n/a |
| PSS under load | 247 MB | 242 MB | 150 MB: still FAIL |
| PSS after idle | 227 MB (10 min) | 242 MB (30 s) | 120 MB: still FAIL |
| `cache.db` | 183 MB | 127 MB | 128 MB soft cap: OK |

The cache fix shows up at start (about 37 MB less) and in the file size. It
does not show under load. A run with `GODEBUG=gctrace=1` explains why:

| Stage | PSS | Anonymous | Go live heap after GC | Go heap at last GC |
|---|---|---|---|---|
| start | 148 MB | 73 MB | 25 MB | 41 MB |
| after opening 6 threads | 176 MB | 99 MB | 28 MB | 50 MB |
| after scrolling up | 252 MB | 175 MB | 29 MB | 80 MB |
| after scrolling down | 241 MB | 164 MB | 32 MB | 59 MB |
| 20 s idle | 240 MB | 164 MB | 32 MB | 59 MB |

The Go live heap grows by only about 7 MB, while anonymous memory grows by
about 90 MB during scrolling. I first guessed that most of the non-Go part was
software-rendering buffers. The real-GPU run below shows that guess was
mostly wrong: a real GPU saves only about 23 MB.

## Real GPU, hands-free scenario (Linux, 2026-11-29)

`scripts/bench-memory-scenario.sh` uses the app's own `ui.WithScenario` (opens
10 threads and scrolls each to the top 4 times, no mouse), so it runs on the
logged-in desktop. Machine: AMD Radeon RX 9070 (Mesa radeonsi), Wayland session
with the app on XWayland, inside the `claude` distrobox. The script records
whether the process held a DRI device: "hardware-dri" below means yes. Same
seeded cache (200 x 2,000), working tree of 2026-11-29 with the owners' memory
fixes, median of 3 runs, 120 s idle.

| Measure | Real GPU (hardware-dri) | Xvfb software GL | Target |
|---|---|---|---|
| Window mapped | 129 ms | 91 ms | n/a |
| PSS 5 s after window | 176 MB | 197 MB | n/a |
| PSS after scenario | 181 MB | 204 MB | 150 MB: FAIL |
| PSS after 120 s idle | 162 MB | 189 MB | 120 MB: FAIL |
| of which anonymous (idle) | 87 MB | 114 MB | n/a |
| of which file-backed (idle) | 73 MB | 72 MB | n/a |

Reading:

1. Software GL costs about 23 to 27 MB. It is not the main cause. On real
   hardware the app is still about 30 MB over the 150 MB load target and about
   42 MB over the 120 MB idle target.
2. Memory comes back with time: PSS falls about 20 MB between the end of the
   scenario and 120 s idle on both setups (the Go runtime releasing memory). The
   idle target is therefore judged after a wait; this table only waited 2 minutes
   and the earlier 10-minute Xvfb run is not directly comparable (it predates the fixes).
3. File-backed memory is a fixed 73 MB (the binary and shared libraries, AMD's
   driver loads LLVM too). That alone is 61 % of the 120 MB idle target, so
   the anonymous part has about 47 MB of room at idle.
4. Run to run: run 2 of the real-GPU series took 87 s for the scenario against
   12.7 s in the others (the window was probably occluded or throttled), and idle
   PSS ranged 153 to 182 MB. The medians are the figures to use.
5. Not covered here: the mouse-driven path (`make bench-memory`) on real
   hardware, 10-minute idle, and macOS.

## After the idle memory release (#25, uncommitted, Xvfb software GL, 2026-11-29)

go-core-engineer found that an idle Go heap stayed resident at its growth
target (83 MB resident for 33 MB live) and fixed it with GOGC 50 plus a Go and
glibc memory release after 2 s of inactivity (`internal/memtrim`). `membench`
now applies the same settings. Same hands-free scenario and cache, median of
3 runs, 120 s idle:

| Measure | Before (Xvfb) | After (Xvfb) | Target |
|---|---|---|---|
| PSS 5 s after window | 197 MB | 184 MB | n/a |
| PSS after scenario | 204 MB | 167 MB | 150 MB: still FAIL by 17 |
| PSS after 120 s idle | 189 MB | 167 MB | 120 MB: still FAIL by 47 |
| of which anonymous (idle) | 114 MB | 93 MB | n/a |

The real-GPU re-measure of this change is pending the user's OK for a window on
the desktop.

## Real GPU after the idle memory release (#25, 2026-11-29)

Same hands-free scenario as above (`BENCH_DISPLAY=current`, hardware DRI seen in all 3 runs, 10 threads x 4 scrolls, 120 s idle, median of 3, membench with `memtrim.Apply()`).

| Measure | Before #25 | After #25 | Target |
|---|---|---|---|
| PSS 5 s after window | n/a | 168 MB | n/a |
| PSS after scenario | 181 MB | 146 MB | 150 MB: pass (4 MB margin) |
| PSS after 120 s idle | 162 MB | 146 MB | 120 MB: fails by 26 MB |
| Anonymous / file-backed (idle) | n/a | 69 / 75 MB | n/a |

Caveats: idle was held 120 s, not the 10 min of the target. The transient peak (168 MB, 5 s after the window) is above 150 MB. Idle equals loaded, so memory is released after the scenario but not below it. File-backed 75 MB (GL driver and libraries) is outside the app's control, so the 120 MB idle target needs anonymous memory near 45 MB or less.

### Real GPU, 10 minutes idle (the target is judged here)

Same build and scenario, `BENCH_IDLE_SECS=600`, hardware DRI in all 3 runs, median of 3, colour emoji on. The build INCLUDES the idle cache flush (internal/ui/idle_flush.go, file dated before the build; now committed in 6090a12). The 120 s row above was built before the flush existed.

| Measure | Result | Target |
|---|---|---|
| PSS 5 s after window | 168 MB | n/a |
| PSS after scenario | 144 MB | 150 MB: pass (6 MB margin) |
| PSS after 10 min idle | 137 MB | 140 MB: pass (3 MB margin); 120 MB stretch: 17 MB over |
| Anonymous / file-backed (idle) | 59 / 75 MB | n/a |

Reading: with the flush, idle memory is 9 MB below the 120 s row (which had no flush; part of that is the extra time). It keeps falling slowly after the first 2 minutes (146 MB at 120 s, 137 MB at 10 min, anonymous 69 to 59 MB). The 75 MB file-backed part (GL driver, libraries) does not move. Raw log: `bench-results/gpu-25-idle600.log`.

## Contact photos in the list (#21 T5, Xvfb software GL, 2026-11-30)

Every one of the 200 conversations has a cached synthetic photo (`BENCH_PHOTOS=1`: generated 256 px pictures through `avatar.Process`, about 16 KiB per record). Two builds of `tools/membench`: list photos off (what release ships) and on (`-X messages-native/internal/config.avatarsInListFlag=true`). Same hands-free scenario, 150 s idle, median of 3.

| Measure | List photos off | List photos on | Difference |
|---|---|---|---|
| PSS 5 s after window | 178 MB | 177 MB | -1 MB |
| PSS after scenario | 173 MB | 170 MB | -3 MB |
| PSS after 150 s idle | 159 MB | 157 MB | -2 MB |
| Anonymous / file-backed (idle) | 83 / 73 MB | 81 / 72 MB | n/a |

Result: no measurable cost. The differences are below the run-to-run noise (about 2 to 3 MB) and have the wrong sign, so the cost of photos in the list is 5 MB or less, which meets the rule (`AvatarsInList` may be turned on only if it costs 5 MB or less). Screenshots `bench-results/t5-shot-off.png` (initials) and `t5-shot-on.png` (photos in the rows) show that the photos really render in the "on" build.

Caveats: software GL, not the real GPU (a real-GPU confirmation is pending the window after #18). The scenario shows about 7 list rows at a time and the app keeps 32 decoded photos, so this measures the steady cost of a few dozen photos, not 200 decoded at once. Whether the benchmark participants count as contacts depends on the temporary `hasContact` shim (see the note in `tools/membench/photos.go`). The run did not test fetching photos from a phone.

## Open defect found while building this (not a memory issue)

With the current uncommitted `internal/ui` changes, a left click on a
conversation row no longer opens the thread (hover works, the right pane stays
on "Select a conversation"). The same click opens it at commit d7bc634. Repro:
`make bench-memory-quick` fails with "the first click did not open a thread".
Cause (confirmed by fyne-ui-engineer): `rowHolder` implemented
`SecondaryTappable` only, so the GL driver sent every press to it and the list
item never saw the click. Fixed in the working tree, with
`TestRegression_ClickOpensConversation`. Re-verified here: the benchmark's
first-click guard passes again.

## Honest reading (current, after #25)

Latest and authoritative: the real-GPU rows (hardware DRI, 10 threads x 4 scrolls, median of 3, colour emoji on).

1. **Loaded and idle pass.** 144 MB loaded (target 150) and 137 MB after 10 min idle (target 140, 3 MB margin; 120 MB stretch goal is 17 MB over). First paint is far under 1 s (about 0.1 to 0.25 s).
2. **What is left.** At idle, 59 MB is anonymous (Go heap about 40 MB, GL driver and glibc the rest) and 75 MB is file-backed (GL driver and libraries), which the app cannot reduce. The owners estimate the remaining options: Fyne shaping cache about 10 MB (needs a Fyne patch), dropping colour emoji 10 to 18 MB (declined). Reaching 120 MB needs both.
3. **The 137 MB run included the idle cache flush** (the 120 s row of 146 MB did not), so flush and extra idle time cannot be separated on hardware. fyne-ui-engineer measured the flush separately on Xvfb (software GL, 200 x 2,000, same scenario, from a private copy of the tree): PSS 166 MB at +5 s and +70 s, 153 MB at +100 s and +130 s (anonymous 90 to 77 MB). The flush fired at +75 s and +90 s, after the Controller's own 2 s release, so the 13 MB comes from the flush and not from elapsed time. That is a report by fyne-ui-engineer, not a QA measurement, and it is not repeated on hardware. The chief-of-staff decided not to spend another window on it.
4. **Peak.** 168 MB 5 s after the window opens, above 150 MB for a few seconds.
5. **Xvfb numbers are not representative** (software rendering adds libraries and buffers); use the real-GPU rows. The earlier "No real-GL measurement yet" and "cache costs RAM / memory not returned / cache.db 183 MB" findings in the older sections are fixed by the owners (see the rerun sections).
6. **Not covered:** a cold file cache, a real network connect, the mouse-driven path on real hardware, Wayland (the run used the X session of the desktop).
7. **Accepted gate:** 140 MB idle after 10 minutes. The latest run passes by 3 MB; older 146 MB results exceed the gate. 120 MB remains a stretch goal, not a release gate.

macOS is covered separately, see "macOS (ticket #24)" below.

## Baseline

Record new baselines below with date and commit. A regression of more than 10 %
against the previous row fails.

| Date | Commit | Display | Loaded PSS | Idle PSS | First paint |
|---|---|---|---|---|---|
| 2026-11-28 | uncommitted | Xvfb software GL | 247 MB | 227 MB | 255 ms |
| 2026-11-29 | uncommitted (#25, before idle flush) | Xvfb software GL | 167 MB | 167 MB (120 s) | 175 to 255 ms |
| 2026-11-29 | uncommitted (#25, with idle flush) | real GPU (hardware DRI) | 144 MB | 137 MB (600 s) | 100 ms to window |

## macOS (ticket #24)

Status: the workflow, macOS script, and Swift helper were committed in
`8d425a7`; the #24 gate correction is on `main` as `8ca7410`. A user-authorized
dispatch ran on 2026-12-02 with `runs=3` and `idle_seconds=600` at main SHA
`c3ef3f1` ([run 46807765108](https://github.com/mtharpe/messages-native/actions/runs/46807765108)).
Setup, checkout, Go installation, and the environment probe succeeded. The
benchmark failed on its first iteration before opening a window: `run1.stderr`
reports GLFW `NSGL: Failed to find a suitable pixel format` / `FormatUnavailable`.
The TCC probe reported `auth_value=2` for Accessibility and ScreenCapture; QA
found no TCC denial. The uploaded `results.tsv` is empty, so there are no Mac
memory or first-paint measurements and this attempt is not a benchmark pass.
The artifact is `bench-macos` ID `15568958369` and contains `results.tsv` and
`run1.stderr`.

**Hosted-runner diagnosis and rerun path.** The standard `macos-15` label
resolved to an M1 arm64 hosted VM and failed to create an NSGL pixel format.
The pinned `github.com/go-gl/glfw/v3.4/glfw` `v0.1.0-pre.2` version requests
`NSOpenGLPFAAccelerated` and returns `FormatUnavailable` when macOS cannot create
that pixel format; this version has no software-renderer retry. The
[upstream GLFW discussion](https://github.com/glfw/glfw/issues/2080) documents
the same failure and a software-renderer fallback for GPU-less macOS VMs. That
fallback is not present in our pinned binding, and software rendering would
change the graphics baseline, so it is not yet an accepted measurement path.

GitHub lists `macos-15-xlarge` as an M2 runner with eight GPU hardware-acceleration
cores ([runner specifications](https://docs.github.com/en/actions/reference/runners/larger-runners)).
Larger runners are available only to organizations and enterprises on GitHub
Team or GitHub Enterprise Cloud, and require runner-group access and billing
configuration ([eligibility and access](https://docs.github.com/en/actions/how-tos/manage-runners/larger-runners/use-larger-runners)).
This repository is owned by a personal account, so that runner is not available
to it as currently configured. No runner migration, billing change, workflow
change, or rerun has been authorized. Do not dispatch another 3-run/600-second
job until a repeatable window/GL path is selected and validated.

**Real-Mac measurement path (unvalidated).** Use a physical Mac running macOS
13 or later in an active logged-in GUI session. Install Go 1.27.4 and Xcode Command Line Tools
(`swiftc`); grant Accessibility and Screen Recording permission to Terminal
and any process macOS prompts for; keep the session awake during the three runs.
From the repository checkout, run
`BENCH_RUNS=3 BENCH_IDLE_SECS=600 scripts/bench-memory-macos.sh`. The script
seeds its own synthetic cache and does not require Google cookies, a phone, or a
live account. Send `results.tsv`, `report.txt`, and the run screenshots to QA.
This path is not yet validated; #24 remains open until an operator supplies a
complete three-run artifact for QA to review against the raw-kB gates.
Per the standing rule, QA does not use `gh` or HTTPS for GitHub.

The workflow collects and uploads measurements; it does not fail when a
threshold is exceeded. A green run means data collection completed, not that
the benchmark passed. The reviewer records manual pass/fail from the raw median
values in `results.tsv`: column 6 (`load_settled`) <= 153600 kB (150 MB),
column 7 (`idle`) <= 143360 kB (140 MB) after 600 s, and column 3 (`paint_ms`)
<= 1000 ms. The loaded gate is the settled-load median; column 5's sampled
peak and column 8's process peak are diagnostic only. Do not use rounded whole-
MB values in `report.txt` to decide pass/fail, since they can round an over-limit
value down to the threshold.

- `.github/workflows/bench-macos.yml`: manual (`workflow_dispatch`) job on
  `macos-15`, actions pinned to commit SHAs, uploads `bench-results/` as an
  artifact. It is a report-only measurement job; threshold acceptance is a
  manual review of the uploaded report.
- `scripts/bench-memory-macos.sh`: the same scenario as the Linux script (full
  seeded cache, 10 threads, about 1,100 messages scrolled both ways). Its gates
  are 150 MB loaded, 140 MB idle, and 1 s first paint; 120 MB idle is a stretch goal.
- `tools/macprobe/main.swift`: small Swift helper for window lookup and
  synthetic mouse and scroll events (compiled with `swiftc` on the runner).
  QA tooling only; it is not part of the Go module or any release build.

How it works, and what it cannot show:

- **Window and input.** Window creation requires a usable NSGL pixel format.
  The standard `macos-15` hosted run had a logged-in GUI session but failed
  before a window opened; see run 46807765108 above. When GL context creation
  succeeds, the window is found with the CoreGraphics window list. Synthetic
  clicks need Accessibility permission; screenshots need Screen Recording
  (macOS TCC permissions); neither is
  guaranteed or reliably grantable on the hosted runner. The workflow attempts
  a best-effort TCC status query but cannot grant permissions; the script fails
  clearly when input or capture is unavailable.
  The script checks that the first click opened a thread (the thread pane
  screenshot must grow) and stops with a clear error if not. On a physical Mac,
  grant the relevant TCC permission and rerun if that check fails; a permission
  grant does not fix the hosted NSGL pixel-format failure described above.
- **Memory is physical footprint, not PSS.** It is read with `vmmap -summary`
  ("Physical footprint" and its own peak). It includes compressed pages and
  graphics memory charged to the process, and it leaves out the shared-cache
  system libraries. It is the figure Activity Monitor shows, and the number to
  compare with the 140 MB idle and 150 MB load gates on a Mac (120 MB idle is a
  stretch goal), but it must not be
  compared with the Linux PSS rows.
- **Graphics.** Standard `macos-15` is a hosted VM, but this run did not expose
  a usable accelerated NSGL pixel format. Do not infer that a runner label
  guarantees an OpenGL-capable window; record the actual runner and renderer
  for each measurement. Larger runner types are discussed above but are not
  available to this personal repository as currently configured.
- **Cold start.** The window-shown time is polled every 5 ms. First paint is
  inferred from the window screenshot's PNG size passing 30,000 bytes
  (`BENCH_PAINT_BYTES`); that threshold is a heuristic calibrated on Linux
  screenshots and must be checked against the first run's saved
  `run<N>-1-painted.png`. The resolution is about 100 ms.
- **Layout constants** (row spacing, title bar height, first row position) are
  measured on Linux or estimated, since there was no Mac to measure on. The
  first-click check is what catches a wrong guess.
- **Untested code.** The Swift helper and the shell script were checked only
  with `shellcheck`, `bash -n` and `actionlint` on Linux, not run on macOS.
