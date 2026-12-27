# Software playback comparison — Debian 13.7 cloud

Independent test-only checkout. Runtime packages extracted for tests, no user media,
no GPU or physical audio device. Original testsrc2 patterns and silent AAC.

## Runtime provenance

- Debian archive Trixie signed InRelease copied from the verified APT staging
  directory, then independently verified with Debian archive keyring
  using `sqv --cleartext`. Three signatures accepted.
- The uncompressed amd64 Packages index SHA-256
  `2efd6103f013081f8118f4c9f228739bc97bff2e4e1de496f80458c7e72a24ac`
  matches the signed release entry. The extraction helper verified
  every downloaded package's length and SHA-256 against this index before
  extracting into workspace only.
- VLC/libVLC 3.0.24-0+deb13u1, Debian development provenance reported by
  VLC binary as 3.0.24 Vetinari. We used software decoder and RV32 video
  memory callback output, with dummy audio, no plugin cache. Some unrelated
  optional VLC plugins have unresolved dependencies; required MP4/H.264/AAC
  decoder, swscale and vmem modules loaded.
- Tonton source copied from root working integration on Dec 27 11:23 WIB
  into a separate test checkout; engine optimization continued afterwards.
  It uses installed GStreamer for System and verified local
  libmpv for Advanced via LD_LIBRARY_PATH, with null audio on Advanced.

## Fixture identity

Both fixtures are 30-second 24fps H.264/AAC MP4 with original FFmpeg testsrc2
video, stereo silence, a large center patch red/green/blue changing every
2 seconds. FFmpeg fixed 2-thread ultrafast encoding, 48-frame GOP.

- `fixtures/720p.mp4`, 1280×720:
  SHA-256 `26a88ae25569ec9d6cb6a3d2d9136a0dc91ad2bd0cd121c7bc9764988b99a55a`.
- `fixtures/1080p.mp4`, 1920×1080:
  SHA-256 `1ed1a1db24dca8f485abe5354ed9bf27c0cc2079e868db051ca343ae419a4133`.

## Measurement boundary

The independent first-frame test waits until the actual decoded visible
center patch is red. Playing seek measurement uses alternating large jumps
(10.5s → 18.5s → 2.5s → repeat), a unique marker color after each seek,
and checks reported position within -250 to +1250 ms of requested
position (as playback intentionally continues; the upper bound stays inside
the same 2-second marker interval). The actual observed position delta is
recorded. Resume requires clock >= requested position +300ms. All twenty
cycles must finish, with four-second seek and three-second resume timeout.

This observation window is not a claim of seek precision. The separate
earlier strict gate used ±250ms and target sequence 2.5 → 10.5 → 18.5.
VLC and Advanced passed 20/20 there. GStreamer System failed the strict
playing gate because reported clock had already advanced beyond the
narrow observation window, though earlier separate paused actual-marker
soak passed 20/20. The strict failure is retained, not erased. The initial VLC paused-seek experiment did not deliver a fresh displayed marker; see the clarification below.

The native callback returns an opaque monotonic picture ID, samples actual
RV32 pixels on unlock, and only counts a marker on corresponding display
callback. It bounds retained picture tokens. This avoids position-only
false passes and avoids reading overwritten video buffers. Tonton runs
actual MyGo headless app UI at 800×560, samples rendered screenshot pixels.
VLC does not include desktop chrome or GPU renderer and its callback does
not rasterize a separate app UI. Therefore process CPU/RSS/latency numbers
are an informative engine-path reference, NOT an apples-to-apples desktop
VLC speed, battery, graphics, surround or smoothness comparison.

To reproduce with the current source and installed Debian 13 runtime dependencies, run `benchmarks/run-compare.sh /path/to/results` from the repository root. It builds a fresh test executable, generates the silent fixtures if absent, and runs each engine separately. Fresh process per case, sequential cases,
but cloud CPU shared with independent root work.

## Results (first complete observation-gate run)

All six 20-cycle cells completed (120 total). Process CPU includes native
threads; RSS includes language runtime and decoded/rendering surfaces.
The cloud reported nine CPUs (AMD EPYC 7763); no /dev/dri or /dev/snd.

| Source | Path | First picture ms | Seek median/p95/max ms | Cycle wall s | CPU s | RSS before/peak/after MiB | Max observed clock delta ms |
|---|---|---:|---:|---:|---:|---:|---:|
| 720p | VLC memory callback | 972 | 95 / 193 / 530 | 11.88 | 17.33 | 16.4 / 127.2 / 43.4 | 6 |
| 720p | System GStreamer | 1930 | 378 / 671 / 917 | 10.94 | 29.20 | 18.9 / 95.3 / 68.9 | 471 |
| 720p | Advanced libmpv snapshot | 987 | 134 / 181 / 347 | 8.30 | 17.98 | 19.1 / 140.3 / 139.3 | 83 |
| 1080p | VLC memory callback | 517 | 328 / 666 / 671 | 16.08 | 28.77 | 20.8 / 210.6 / 58.7 | 162 |
| 1080p | System GStreamer | 1600 | 912 / 1442 / 1676 | 24.63 | 63.57 | 19.0 / 141.3 / 88.3 | 1194 |
| 1080p | Advanced libmpv snapshot | 901 | 209 / 472 / 807 | 9.64 | 23.09 | 18.9 / 186.3 / 186.2 | 333 |

Advanced native decoder/output drop counters were both zero in these two
runs; rendered/UI-replaced frame counters were 189/15 at 720p and 201/30
at 1080p. Those replacement counters are not decoder drops or proof of
perceived smoothness. VLC memory-output callback counted 268 and 311
displayed frames respectively, not directly comparable to Tonton app
UI frames. Baseline strict run showed much larger variability (Advanced
p50 410ms versus 134ms here), so use this single series to establish
capability and test coverage, not stable relative speed. RSS after close
does not establish a leak or absence of a leak: native/Go/Python allocators
can retain previously allocated memory.

### Paused-seek clarification

Initial VLC memory-callback experiments issued pause and seek immediately;
two attempts did not display a new marker at the reported paused target.
A final **single-cycle** probe waited for libVLC's actual Paused state
before issuing the seek (at 10.5s): it passed with new displayed marker
in 94.6ms, clock delta 0ms. This indicates that the original failure was
likely a pause/seek command-order race in this harness, not a demonstrated
general VLC limitation. A complete twenty-cycle paused comparison was
not run. The six-cell 120/120 series above is playing-mode only.

## C3 repeat using the same fixtures

A later fresh-process series ran both Advanced renderers under shared cloud load (including concurrent validation). All four cells completed 20/20 playing observations; none establishes physical GPU performance.

| Source | Renderer | First picture ms | Seek median/p95/max ms | CPU s | Peak RSS MiB |
|---|---|---:|---:|---:|---:|---:|
| 720p | Software | 320 | 231 / 685 / 922 | 17.53 | 142.0 |
| 720p | EGL llvmpipe | 1698 | 364 / 1074 / 1102 | 28.70 | 199.2 |
| 1080p | Software | 571 | 254 / 543 / 640 | 21.10 | 190.1 |
| 1080p | EGL llvmpipe | 1621 | 541 / 1000 / 1065 | 40.57 | 242.7 |

All four reported zero native decoder/output drops during this seek series. This reinforces avoiding software EGL in automatic mode; it is not evidence against GPU OpenGL on a physical device. The software renderer typically opened sooner than the earlier snapshot, but timing variance prevents claiming a consistent speedup.

## C10 actual native Wayland window

[Hosted C10 system job](https://github.com/ryandaaa/tonton/actions/runs/52062490180) used the extracted development package and a private Weston software compositor. Both modes used the same generated 720p/24fps fixture, fresh isolated profiles, around eight seconds of steady playback, and libmpv software output with null audio. This exercised actual native window rendering, not just the headless UI tester.

| Mode | Wall s | Media progress s | Process CPU s | Peak RSS MiB | Rendered / consumed / replaced |
|---|---:|---:|---:|---:|---:|
| Event-driven notification | 8.085 | 8.083 | 15.60 | 162.4 | 194 / 194 / 0 |
| 16 ms polling | 8.042 | 8.042 | 15.36 | 161.9 | 193 / 193 / 0 |

Both had zero reported decoder/output drops. All delivered frames reached the UI. No measurable CPU or memory improvement is established by this one short software-compositor sample; event-driven delivery is retained for explicit coalesced frame/paused update semantics, not a speculative performance claim.

## C22 native virtual display resolution comparison

[Hosted comparison](https://github.com/ryandaaa/tonton/actions/runs/52071730120) uses the same generated 4K/24fps source, actual fullscreen native Wayland window, software compositor/renderer, null audio, and isolated fresh profiles.

| Virtual display / quality | Rendering raster | Wall s | Media progress s | CPU s | Peak RSS MiB | Rendered / delivered / replaced | Delivered FPS |
|---|---|---:|---:|---:|---:|---:|---:|
| 4K / Auto | 1920×1080 | 10.054 | 10.042 | 33.09 | 423.6 | 241 / 30 / 211 | 2.98 |
| 4K / Full | 3840×2160 | 10.014 | 10.083 | 26.11 | 507.5 | 242 / 132 / 110 | 13.18 |
| 1080p / Auto | 1920×1080 | 10.066 | 10.083 | 14.88 | 343.5 | 241 / 240 / 2 | 23.84 |

The last counters are independent sampled renderer/UI counters, not an assertion that their sum is exact. All reported native decoder drops were zero; output drops were 0, 2 and 0 respectively. Actual native presentation, not decoder clock alone, is the criterion. The matching 1080p display was near real-time, while neither 4K virtual display mode was. This implicates downstream software presentation/scaling cost under the test environment; it does not establish a physical GPU limitation, or a reason to change the quality default.

## C22 allocator retention diagnostic

[Hosted diagnostic](https://github.com/ryandaaa/tonton/actions/runs/52071730133), 24 actual decoder reopens per profile, logged RSS before and after genuine teardown, developer-only Go collection, and developer-only glibc trim. Values below are MiB.

| Mode | Baseline | Peak | After normal stop + Go GC | After glibc trim | Released by trim |
|---|---:|---:|---:|---:|---:|
| Reopen only | 148.4 | 259.3 | 222.8 | 129.2 | 93.5 |
| Reopen + resize | 148.5 | 273.8 | 224.1 | 133.6 | 90.6 |

Both trim calls returned success. This is evidence of allocator-retained free pages, not an unconditional absence of leaks. The diagnostic is build-tagged; normal production operation does not call malloc_trim or force Go GC.

## 14:25 WIB — repeated paused-seek comparison

Same two original 30-second fixtures (both SHA256 hashes rechecked), fresh
process per path, 20 actual different-marker seeks per cell. This is a
later development snapshot with the same playback engine code as C25, not
the old 11:23 snapshot. Native clock must be settled after pause; the
reported position must be within ±250ms and the actual visible color
must change to the target marker. VLC additionally requires a fresh
display callback ID. Resume advances at least 300ms before the next
pause. These are headless/software-only tests on shared cloud resources;
a local build overlapped parts of the second series. Not physical
desktop parity or a latency SLA.

The first repeat exposed a harness issue: System's active playback
advanced during expensive headless UI polling, so the pre-seek color
already matched the next target at cycle 4 (720p) and cycle 8 (1080p).
These were incomplete cells, not proof that the codec cannot seek.
Advanced passed both 20-cycle cells, with observed clock deltas all
0ms and p50/p95 259/561ms (720p), 589/920ms (1080p). Both VLC memory
callback cells timed out with a correct paused position but no new
visible marker; 1080p timed out on its first seek.

The second series observes the native clock directly for pause and
resume rather than forcing an expensive headless redraw on every clock
poll. Actual paused seek pictures still require rendered pixels, not
clock alone. It repeats all six cells; incomplete results are preserved:

| Source | Engine path | Completed | First picture ms | Seek p50/p95/max ms | Cycle wall s | Process CPU s | Peak RSS MiB |
|---|---|---:|---:|---:|---:|---:|---:|
| 720p | VLC memory callback | 1/20 (cycle 2 failed) | — | — | — | — | — |
| 720p | System GStreamer | 20/20 | 2522 | 511 / 1156 / 1486 | 31.09 | 51.85 | 101.2 |
| 720p | Advanced libmpv SW | 20/20 | 1416 | 346 / 885 / 2098 | 22.23 | 43.53 | 148.0 |
| 1080p | VLC memory callback | 1/20 (cycle 2 failed) | — | — | — | — | — |
| 1080p | System GStreamer | 20/20 | 15295 | 1648 / 3952 / 5953 | 83.86 | 163.72 | 151.1 |
| 1080p | Advanced libmpv SW | 20/20 | 646 | 448 / 1189 / 1541 | 22.82 | 53.83 | 188.9 |

The four Tonton cells had all twenty reported position deltas equal
to 0ms and actual new marker colors. Advanced reported zero native
decoder/output drop counters in both cells; MyGo headless UI frame
replacement was substantial and independent of those counters. System
does not expose equivalent decoder counters. The nominal polling deadline
can be overrun by a synchronous headless raster call; the measured elapsed
latencies (including the 5.95s System outlier) are reported instead of
claiming a hard 4s limit.

In both second-series VLC failures, its native state was Paused (4) and
reported target time 18500ms, but the displayed color remained the
previous blue marker instead of red. The actual memory callback did not
provide a matching new picture within the observation window. This is
a repeatable limitation of this **specific VLC memory-output harness**,
not evidence that the ordinary VLC desktop cannot seek while paused.
Do not rank whole desktop players from it. The earlier playing-mode
comparison remains the complete six-cell engine reference.

Reproduce on a system with the same runtime dependencies using
`bash benchmarks/run-compare.sh /path/to/fresh/results paused`. The
playing mode remains the default. The script reports failure for any
incomplete cell and retains individual results/errors; never treat an
incomplete reference comparison as a performance assertion.
