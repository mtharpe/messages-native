# Memory and cold-start benchmarks (ticket #16)

Owner: QA. Targets (ADR-001 section 0): at most 150 MB PSS under load, at most
120 MB PSS after 10 minutes idle, first paint within 1 s from the cache.

Run it: `make bench-memory` (3 runs, 10 min idle, about 40 min) or
`make bench-memory-quick` (1 run, 30 s). Needs `xdotool`, ImageMagick and
`xvfb-run` (in the `claude` distrobox: `sudo dnf install xdotool xwininfo`).
Output lands in `bench-results/` (gitignored): `report.txt`, `results.tsv` and
three screenshots per run (painted, scrolled to oldest, loaded).

## What is measured

- `tools/membench` fills the real encrypted cache (bbolt + AES-GCM) with 200
  conversations x 2,000 messages, then starts the real `ui.RunWith` over the
  real `app.Controller`, already paired to the fake Messenger. This is a warm
  start from the cache. App code is not modified.
- PSS comes from `/proc/<pid>/smaps_rollup` (also anonymous / file-backed split).
- Load: open 10 threads (6 visible rows, then the list is wheel-scrolled), then
  4,000 wheel clicks up (about 1,100 messages, down to the oldest cached) and
  4,000 back down, driven with `xdotool`.
- First paint = from `exec` until the window holds 100 or more unique colours
  (polled every 20 ms with ImageMagick `import`), so its resolution is about 30 ms.
- Median of 3 runs.
- Guard: the run fails (and saves `run<N>-click-failed.png`) if the first click
  does not open a thread, so a broken UI cannot produce load numbers. The
  harness refuses a directory not created by `membench seed`, because its fixed
  key would make the app wipe a real cache.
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

## Honest reading

1. **Not representative.** Xvfb forces software rendering (llvmpipe), which adds
   about 50 MB of libraries plus its own render buffers, all inside the app's PSS.
   A real GPU driver has its own cost but a smaller one. Subtracting only the
   two Mesa libraries, loaded PSS would be about 195 MB. That figure is an
   **estimate, not a measurement**, and still above 150 MB.
2. **No real-GL measurement yet.** The harness drives the mouse, so it was not
   run on the user's live desktop. A real-GL number needs a dedicated session or
   a GPU-backed X server, or a manual `smaps_rollup` reading of `make run`.
3. **The cache costs real RAM.** Against the tiny-cache baseline, the full cache adds
   about 31 MB at first paint, 75 MB under load and 55 MB after idle, all in
   anonymous memory (file-backed stays at 73 MB). This is the part the app
   owns, and it is the part to optimise first.
4. **Memory is not returned.** PSS 5 s after first paint is 179 MB, and 227 MB
   after 10 min idle following the load. It never goes back to the first-paint level.
5. **`cache.db` is 183 MB**, above the 128 MB soft cap, after the app's own
   `Maintain` (the fixture seeds about 890 B per message on disk).
6. **Cold start is well within budget** (255 ms), but it is measured with the
   fake Messenger and a warm file cache. A cold file cache and a real network
   connect are not covered.
7. **Input is approximate.** Row spacing (78 px) and the scroll distance
   (about 0.28 messages per click) were measured on this layout, and the
   scripted run does not verify that all 10 threads are distinct. The
   screenshots do show the thread switching and the oldest messages being reached.

macOS is covered separately, see "macOS (ticket #24)" below.

## Baseline

Record new baselines below with date and commit. A regression of more than 10 %
against the previous row fails.

| Date | Commit | Display | Loaded PSS | Idle PSS | First paint |
|---|---|---|---|---|---|
| 2026-11-28 | uncommitted | Xvfb software GL | 247 MB | 227 MB | 255 ms |

## macOS (ticket #24)

Status: the run is written but has NOT been executed yet, so there are no macOS
numbers. It needs the files below committed and pushed to GitHub, then started
by hand from the Actions tab (or by the release-engineer). Per the standing rule, QA does not use `gh` or HTTPS for GitHub.

- `.github/workflows/bench-macos.yml`: manual (`workflow_dispatch`) job on
  `macos-15`, actions pinned to commit SHAs, uploads `bench-results/` as an
  artifact. A draft for the release-engineer, who owns workflow files.
- `scripts/bench-memory-macos.sh`: the same scenario and targets as the Linux
  script (full seeded cache, 10 threads, about 1,100 messages scrolled both ways).
- `tools/macprobe/main.swift`: small Swift helper for window lookup and
  synthetic mouse and scroll events (compiled with `swiftc` on the runner).
  QA tooling only; it is not part of the Go module or any release build.

How it works, and what it cannot show:

- **Window and input.** There is no display to attach: a hosted macOS runner
  has a logged-in GUI session, so the app opens a normal window, found with the
  CoreGraphics window list. Synthetic clicks need the Accessibility permission
  and screenshots need Screen Recording. Neither is guaranteed on the runner.
  The script checks that the first click opened a thread (the thread pane
  screenshot must grow) and stops with a clear error if not, so a first run may
  need a permission fix and a rerun.
- **Memory is physical footprint, not PSS.** It is read with `vmmap -summary`
  ("Physical footprint" and its own peak). It includes compressed pages and
  graphics memory charged to the process, and it leaves out the shared-cache
  system libraries. It is the figure Activity Monitor shows, and the number to
  compare with the 120 MB and 150 MB targets on a Mac, but it must not be
  compared with the Linux PSS rows.
- **Graphics.** The runner is a virtual machine with a paravirtualised GPU, so
  this is not a bare-metal GPU either. Treat the numbers as indicative.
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
