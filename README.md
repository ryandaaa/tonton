<div align="center">
  <img src="packaging/tonton.svg" width="76" alt="Tonton icon" />
  <h1>Tonton</h1>
  <p><strong>Your films, your collection.</strong></p>
  <p>A native, local-first video player for desktop.</p>
</div>

<p align="center"><sub>0.1.6 development preview &nbsp; | &nbsp; Go / MyGo / GStreamer / libmpv</sub></p>
<p align="center"><a href="#development-build"><strong>Build preview</strong></a> &nbsp;&nbsp; <a href="#whats-new-in-development">What's new</a> &nbsp;&nbsp; <a href="docs/0.1.6-GATES.md">Release gates</a> &nbsp;&nbsp; <a href="https://github.com/ryandaaa/tonton/tree/main">Stable source</a></p>

<p align="center"><img src="docs/home.jpg" width="100%" alt="Tonton home with sample artwork and video collections" /><br /><sub>Historical native MyGo headless render with sample artwork; not a current 0.1.6 screenshot.</sub></p>

<table>
  <tr>
    <td width="50%"><img src="docs/library.jpg" width="100%" alt="Video library" /><br /><sub>Library</sub></td>
    <td width="50%"><img src="docs/player.jpg" width="100%" alt="Native player with a synthetic video test pattern" /><br /><sub>Playback test pattern</sub></td>
  </tr>
</table>

Tonton is a native Go/MyGo video player, without a browser or webview. The stable source is [0.1.5 on main](https://github.com/ryandaaa/tonton/tree/main). This branch contains the **experimental 0.1.6** work, not a stable release. The owner's physical device and full release-gate checklist remain open. No public GitHub Release package is currently published.

## What's new in development

- Incremental local library index, folder watching, bounded background artwork/probes, resume and watched state. Unavailable sources remain visible, and settings keep a verified previous generation.
- File-manager opening, multiple files and native drop queue the remaining videos after opening the first. Playlists and series retain their order across pages. Continue picks an unfinished episode or the first unwatched one.
- Optional Advanced playback via libmpv on Linux: embedded audio/subtitle selection, direct external audio attachment, ASS/SSA styling, subtitle sync and live playback tools.
- Chapters, fit/fill, aspect correction, quarter-turn rotation, A–B loop, frame stepping, resolution caps and an actual displayed-frame export (no overwrite).
- Playback retry for explicit HTTP(S) and synthetic HLS streams, measured Advanced buffering, and standard MPRIS controls on a local Linux session bus.
- The System GStreamer engine remains the default. Advanced is experimental; actual codec support depends on the runtime and hardware.

### Playback engines

| System (default) | Advanced (experimental) |
| --- | --- |
| Native GStreamer backend | Native libmpv client/render API via purego |
| Basic playback, seek, retry | Embedded tracks, direct external audio, styled subtitles |
| Explicit temporary compatibility/audio fallback with cancellation and original-file checks | Chapter/loop/frame tools, source/raster diagnostics and session audio-device selection |

Advanced software and EGL renderers are not zero-copy; high-resolution physical GPU behavior is not verified. The resolution cap applies to the display raster and does not assert physical GPU throughput. Debug information reflects actual decoder and raster state; copied information excludes file paths and stream addresses. A saved frame captures the displayed raster, including native styled subtitles, without player chrome.

## Development build

On Debian 13 amd64, install Go 1.27.3+ and distro GTK 3, FFmpeg and GStreamer libraries. Optional Advanced needs the distro `libmpv2`. Use the private prerelease builder:

```sh
git clone --branch dev/playback-016 https://github.com/ryandaaa/tonton.git
cd tonton
go test -mod=readonly ./...
sh packaging/debian.sh
```

This produces a package under `dist/` labelled `0.1.6~dev`, not the stable release. To specify a version-labelled private test build, use `TONTON_DEV_VERSION=0.1.6~dev4 sh packaging/debian.sh`. See [physical acceptance instructions](docs/DEVICE-TEST-016.md).

## Keyboard essentials

| Shortcut | Action |
| --- | --- |
| Space / M | Play-pause / mute |
| ← / → / ↑ / ↓ | Seek ten seconds / volume 5% |
| Ctrl O / Ctrl Shift O | Open local video(s) / add folder |
| Ctrl N / Ctrl F | Open stream / search |
| N / P | Next / previous queued video |
| Enter / F11 / Esc | Fullscreen / exit |
| Page Up / Down | Advanced chapters |
| Comma / period / Shift S | Advanced frame step / save displayed frame |

## Local-first and limitations

Tonton stores local settings, indexed metadata, artwork, resume and watch state in the user's config directory. Only explicit media and URLs are opened; stream addresses are session-only. MPRIS shares only current presentation title and playback state with the local desktop, not paths, URLs, library membership or artwork. Only open trusted media.

**Telegram and online metadata are not implemented in 0.1.6.** [Telegram streaming research](docs/TELEGRAM-STREAMING-RESEARCH.md) documents possible future work, not an available integration.

Synthetic codec and track-switch coverage, virtual MPRIS/PulseAudio, native virtual desktop tests and cross-source compilation are documented. Physical GPU acceleration, physical audio devices, actual high-resolution displays, GNOME behavior, physical network interruption and non-Linux runtime remain unverified. The software virtual 4K result is not proof of 4K performance on a real desktop.

## Development notes

- [Native architecture](internal/README.md)
- [0.1.6 changelog](docs/0.1.6-CHANGELOG.md)
- [Release gates and test recipes](docs/0.1.6-GATES.md)
- [Measured playback comparison](docs/PLAYBACK-BENCHMARK-20261227.md)
- [Physical device acceptance](docs/DEVICE-TEST-016.md)

`MEDIA=1` enables actual GStreamer integration tests; `MPV_TEST=1` enables libmpv tests. Use the full [gate documentation](docs/0.1.6-GATES.md) for matrix, soak and race commands. Dev CI does not publish packages. Historical release notes 0.1.1–0.1.5 are on [main](https://github.com/ryandaaa/tonton/tree/main).

## Credits

Tonton uses [MyGo](https://github.com/egoist/mygo), [GStreamer](https://gstreamer.freedesktop.org/), [FFmpeg](https://ffmpeg.org/), [libmpv](https://mpv.io/), Onest and Go dependencies. See [assets](internal/assets) and [licenses](licenses). [Historical native UI renders](docs) are retained. No project-level license has been declared.

## Rumpun Suite

Tonton is part of an independent family of desktop applications with [Jelajah](https://github.com/ryandaaa/jelajah), [Nada](https://github.com/ryandaaa/nada) and [Baca](https://github.com/ryandaaa/baca).
