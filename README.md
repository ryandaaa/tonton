# Tonton

Native desktop video player from Rumpun Suite using Go and MyGo, without a browser or webview. The published stable version is **0.1.5**. This isolated development branch contains the experimental 0.1.6 work; the owner’s complete release-gate checklist is still open. See [development changelog](docs/0.1.6-CHANGELOG.md), [current development gates](docs/0.1.6-GATES.md), [measured playback comparison](docs/PLAYBACK-BENCHMARK-20261227.md), and [physical device acceptance](docs/DEVICE-TEST-016.md).

On Debian 13 amd64 install the published stable .deb with apt, or extract a private development .deb using the [physical device acceptance instructions](docs/DEVICE-TEST-016.md). Tonton opens local files, folders, playlists and explicit HTTP(S) streams. Click artwork to inspect, hover for Play, or right-click for library actions. File-manager opening and multi-file drop play the first selected video and queue the rest; folder selection adds a source without playing. The local file picker filters supported video/audio/subtitle types.

The development library uses an incremental persisted index, debounced folder watching, bounded background probes and artwork extraction via local FFmpeg/ffprobe. Episode conventions like Series.S01E02.mp4 and same-named artwork are supported; distinct folders remain separate series. Resume, watched state, playlists and settings are local under the user's tonton configuration directory. Settings preserve a verified previous generation and warn about conflicts or corruption. Unavailable sources stay visible. Only explicit local media and URLs are opened; stream addresses are session-only, not saved to recent history or settings.

The native Linux System engine uses GStreamer and remains the default. Optional **Advanced (experimental)** uses distro libmpv2, with live embedded audio/subtitle selection, direct external audio attachment without copying the video, styled ASS/SSA and subtitle synchronization. System's temporary audio/compatibility copy is labelled explicitly and includes progress/cancellation and original-file checks. Both support basic playback and retry for a failed explicit HTTP stream. Actual codec support depends on installed runtime libraries and drivers.

### Keyboard controls

- Space play/pause; Left/Right seek 10 seconds; Up/Down adjust volume 5%; M toggle mute.
- Ctrl+O open video(s); Ctrl+Shift+O add folder; Ctrl+N open stream; Ctrl+F library search.
- N/P next/previous in queue; Enter or F11 toggle fullscreen; Escape leaves fullscreen/player.
- Advanced: Page Up/Down chapter navigation, comma/period frame step, Shift+S save the displayed video frame.

For source organization see [native architecture](internal/README.md). Run all package tests from this directory.

Build with Go 1.27.3+ using `go test -mod=readonly ./...`. For actual GStreamer tests enable `MEDIA=1`; for libmpv tests enable `MPV_TEST=1` (see the gate documentation). `sh packaging/debian.sh` builds a **private prerelease** package on this branch, not a stable 0.1.6. Native virtual Linux tests and cross-source compilation are verified; actual physical GPU/audio/display and non-Linux runtime are not.

Telegram sources and online metadata are **not** part of 0.1.6 development. The [Telegram streaming research](docs/TELEGRAM-STREAMING-RESEARCH.md) records a possible future architecture but does not imply an implemented integration.

## Native milestones

[Home](docs/home.jpg) / [Light](docs/light.jpg) / [Details](docs/panel.jpg) / [Context menu](docs/menu.jpg) / [Runtime](docs/dropdown.jpg) / [Player with silent test pattern](docs/player.jpg)

The shell and panel tests use the MyGo headless renderer. Set SHOTS=1 only in a development environment with a writable /mnt/data folder and local demo stills. Regular tests do not need those stills.

## Historical comparison with Nada 0.3.30

This paragraph describes the initial 0.1.0 design, not the current development implementation. Shared design decisions include Onest, a narrow navigation rail, a 6 px panel gap, local-first artwork and a settings file. The sidebar uses 180 ms, details 200 ms and menus 140 ms. Reduced motion skips them. Theme colors switch immediately. The catalog pages through 30 local entries at a time. Unlike Nada, this version has manual refresh instead of a watcher, a basic playlist queue, no desktop media bus or connected account, and no release automation. Benchmarking actual display smoothness on Wayland is still pending.

## Historical releases

The following entries describe the state at each released version. They are not claims about the current development branch.

### 0.1.1

Library replaces the two media routes. Episode markers override duration. Non-episodes at least one hour long, or at least twenty minutes with a year in the title, are estimated as movies. Remaining files appear under Other. A title match is a heuristic. Similar show names can merge. Search still finds individual files.

On local decoder failure, Compatibility copy converts the first video and optional first audio track to temporary VP8/Vorbis WebM via FFmpeg. This runs locally and can require substantial time and free disk space. Other tracks, HDR and subtitle streams are not preserved in the copy. The original stays unchanged. Tonton removes the temporary file when playback closes normally. A crash may leave a compat-*.webm file in the config directory. This option does not apply to network streams.

### 0.1.2

External SRT and WebVTT subtitles are rendered as plain text and follow playback time, including after seeking. Styling and embedded subtitle tracks are not supported. External audio replaces the original audio through a temporary local MKV prepared by FFmpeg. Video is copied and audio is encoded to AAC. Preparation needs free disk space and works with local videos only. Playback position and pause state are preserved when switching. The temporary file is removed on normal close. A crash can leave a tonton-audio-*.mkv file in the system temporary directory.

### 0.1.3

Playback shows a brief volume or seek indicator. Repeated seek presses accumulate while the decoder catches up. Settings include System, Light and Dark themes, interface scale from 75% to 200%, reduced motion, playback speed and volume, and local library source management. Scale is limited by the available window size. Preferences are saved locally. System motion follows the desktop's reduced-motion preference.

### 0.1.4

Library scanning processes up to two videos concurrently. Seeking no longer forces the target to zero when a stream reports an unknown duration. Actual stream seeking depends on the source and media backend.

### 0.1.5

A same-named SRT or VTT is loaded automatically with a local video. Subtitle timing can be shifted in the player menu. Library entries remain visible during the current session when a source is temporarily unavailable. Cancelled conversions remove their temporary output, including when playback shuts down during conversion. This version does not yet provide embedded track selection, ASS styling, or direct external audio playback.


## Development branch: experimental Advanced playback

See [0.1.6 release gates](docs/0.1.6-GATES.md). The working 0.1.5 remains the stable package. Debian 13 users can install the distro `libmpv2` to evaluate the optional advanced engine in source builds. Select **Advanced (experimental)** under Settings → Playback; the existing system engine remains default. Advanced supports embedded track selection, direct local audio attachments and native styled subtitles. Debug diagnostics distinguish hardware decoding from the software rendering surface. Do not treat headless or null-audio testing as proof of physical playback.

### Additional development controls

Click the speed button to open playback tools. Advanced adds embedded chapters (Page Up/Down), A–B repeat with a minimum half-second range, and accurate frame stepping (comma/period). Unsupported controls stay hidden in System mode. Local conversion fallback exposes processed progress and cancellation, checks the original and completed output identity, and never replaces a player with an outdated result.

Artwork is loaded in bounded background workers. The incremental library retains unavailable sources, and library settings keep a verified previous generation. Corruption or conflicting writes are reported without silently overwriting originals.

The development branch builds a private prerelease package by default (0.1.6~dev), never the stable package. For a version-labelled **private, prerelease** Debian test package: `TONTON_DEV_VERSION=0.1.6~dev4 sh packaging/debian.sh`. This is not the stable 0.1.6 release; hardware and physical validation gates remain open. Dev CI extracts such a package in an isolated X11 desktop to check native window startup/exit.

File-manager opening, multiple video arguments and native file drop now play the first selected video and queue the rest; folder selection remains library indexing. Ctrl+O opens local video(s), Ctrl+Shift+O adds a folder, Ctrl+N opens a stream, Ctrl+F focuses library search, and M toggles mute while restoring the previous audible volume. The complete playlist remains in order across pagination.

Video view includes fit/fill, aspect correction and safe quarter-turn rotation with source orientation preserved. Local HLS over HTTP was tested with real decoded segment markers; malformed remote playlist and redirect attempts to local files were refused. The Advanced audio-device menu is session-scoped. Actual synthetic virtual PulseAudio routing, mute and device recovery passed; physical devices remain unverified. Native Advanced buffering is based on decoder cache state, and private network recovery was verified with a controlled interrupted HLS source.

Resolution caps are available under Video view (720p performance, 1080p automatic, 4K full display). Playback information distinguishes decoded source dimensions from the actual raster surface. The display cap does not assert physical GPU performance. Advanced Playback information has a Copy information action for the current package version, platform, decoder/renderer, raster and frame counters; no video file paths or stream addresses are included.


Resolution preference is saved across application restarts. Series and playlists retain ordered previous and upcoming videos; while playing, N and P move to the next and previous available item while preserving pause. A finished video is marked watched; right-click to mark/unmark watched or clear a partial resume. Continue selects a partial episode or the first unwatched episode of the same series.

When a local Linux desktop session bus is available, Tonton supports standard MPRIS controls (play/pause, seek, previous/next queued video, stop/restart, volume and rate). Only the current video's presentation title and playback state are shared with the local desktop; paths, URLs, library membership and artwork are not published. Isolated D-Bus tests passed both playback engines; physical GNOME media controls are part of device acceptance.

Advanced Save frame captures a copy of the actual currently displayed video raster (including native subtitle styling) without player chrome, and never replaces an existing file.
