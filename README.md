<div align="center">
  <img src="packaging/tonton.svg" width="76" alt="Tonton icon" />
  <h1>Tonton</h1>
  <p><strong>Your films, your collection.</strong></p>
  <p>A native, local-first video player for desktop.</p>
</div>

<p align="center"><sub>0.1.5 &nbsp; | &nbsp; Go / MyGo / GStreamer</sub></p>
<p align="center"><a href="#getting-started"><strong>Getting started</strong></a> &nbsp;&nbsp; <a href="#features">Features</a> &nbsp;&nbsp; <a href="#build-from-source">Build</a> &nbsp;&nbsp; <a href="https://github.com/ryandaaa/tonton/tree/dev/playback-016">0.1.6 development</a></p>

<p align="center"><img src="docs/home.jpg" width="100%" alt="Tonton home with sample artwork and video collections" /><br /><sub>Native MyGo headless render with sample artwork.</sub></p>

<table>
  <tr>
    <td width="50%"><img src="docs/library.jpg" width="100%" alt="Video library" /><br /><sub>Library</sub></td>
    <td width="50%"><img src="docs/player.jpg" width="100%" alt="Native player with a synthetic video test pattern" /><br /><sub>Playback test pattern</sub></td>
  </tr>
</table>

Tonton plays local video files and explicit stream URLs using Go, MyGo and the platform media backend (GStreamer on Linux). It does not embed a browser or webview. No account, automatic online artwork or demo movies.

**Stable source: 0.1.5 on main.** Active 0.1.6 work is isolated in [dev/playback-016](https://github.com/ryandaaa/tonton/tree/dev/playback-016) and is not a stable release.

## Features

- A native library for movies, series and other videos, with local thumbnails, search, history and saved positions.
- Playlists, contextual actions, artwork inspection, and hover-to-play.
- Local video files and explicit network streams, with seek, fullscreen, volume and playback speed.
- Same-name SRT/VTT subtitle loading, subtitle timing shift, and optional external audio.
- Light/dark/system appearance, reduced motion and 75–200% UI scale.

Local FFmpeg and ffprobe generate artwork and duration caches. Naming episodes like `Series.S01E02.mp4`, with optional `Series.S01E02.jpg` artwork, helps grouping. The library classification is a heuristic, not an online metadata service.

## Getting started

Linux (Debian 13 amd64) is the tested build target. No public GitHub Release package is currently published; build the 0.1.5 Debian package from this checkout:

```sh
git clone https://github.com/ryandaaa/tonton.git
cd tonton
sh packaging/debian.sh
sudo apt install ./dist/tonton_0.1.5_amd64.deb
```

Open Tonton and select + → Open folder or Local video. You can also pass local paths on the command line. Click artwork to inspect, hover for Play, or right-click for library actions. Use Settings to refresh after library changes.

## Keyboard essentials

| Shortcut | Action |
| --- | --- |
| Space | Play / pause |
| ← / → | Seek ten seconds |
| ↑ / ↓ | Adjust volume 5% |
| Enter / F11 | Fullscreen |
| Escape | Exit fullscreen or return to library |

## Local-first and limits

Library paths, cached frames, history and resume positions are ordinary local files in the user's Tonton config directory. Only open trusted media and URLs; stream URLs are not retained in the library. Use a single instance.

0.1.5 does not support embedded audio/subtitle track selection or styled ASS subtitles. The external-audio option makes a temporary local MKV (video copied, audio encoded to AAC); compatibility conversion makes a temporary VP8/Vorbis WebM. These can take time and storage, do not preserve all tracks or HDR, and leave the original unchanged. The app removes temporary outputs on normal close; a crash may leave files. Codec and seek support depend on the source and installed runtime libraries. Telegram, online metadata, and automatic folder watching are not in this version.

## Build from source

Requires Go 1.27.3, GTK 3 and the GStreamer / FFmpeg runtime libraries used by the Debian package.

```sh
go mod verify
go test ./...
MEDIA=1 go test ./...
go build -o tonton .
```

The shell and panel tests use the MyGo headless renderer. Set `SHOTS=1` only in a development environment with a writable /mnt/data and local demo stills. Regular tests do not require those stills. Physical Wayland/display and codec/device combinations still require testing.

<details>
  <summary><strong>Historical source changes (0.1.1–0.1.5)</strong></summary>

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

</details>

## Credits

Tonton uses [MyGo](https://github.com/egoist/mygo), [GStreamer](https://gstreamer.freedesktop.org/), [FFmpeg](https://ffmpeg.org/) and Onest. Font and dependency notices are in [fonts](fonts) and [licenses](licenses). [More native UI renders](docs) are available in the repository. No project-level license has been declared.

## Rumpun Suite

Tonton is part of an independent family of desktop applications with [Jelajah](https://github.com/ryandaaa/jelajah), [Nada](https://github.com/ryandaaa/nada) and [Baca](https://github.com/ryandaaa/baca).
