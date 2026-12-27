# Tonton 0.1.6 — physical device acceptance

The development branch is not a stable 0.1.6 release. Hosted tests establish
software behavior; this checklist covers evidence the container cannot provide.
Use a disposable profile and original/synthetic or personally authorized local
media. Never alter the only copy of a video.

## Generate disposable test files (optional)

From the checkout root, create a **new** folder of original synthetic
test videos, embedded/external subtitles and distinct quiet audio tones:

```sh
sh native/scripts/device-fixtures.sh "$HOME/tonton-device-test"
```

The script refuses an existing destination, uses local FFmpeg/ffprobe only,
and includes expected markers and SHA256 checksums. It does not install
Tonton, access Telegram or download any media. Run playback in a disposable
profile if testing a private development package. A short synthetic clip
checks the feature, not a long physical performance run.

## Try the private package without replacing the installed version

On Debian 13, close your regular Tonton first. With the runtime dependencies
already present and the private development package supplied by the owner,
extract it and use a fresh configuration directory:

```sh
trial="$(mktemp -d "${TMPDIR:-/tmp}/tonton-trial.XXXXXXXX")"
mkdir -p "$trial/config" "$trial/cache"
dpkg-deb -x /path/to/tonton_0.1.6~devNN_amd64.deb "$trial/package"
XDG_CONFIG_HOME="$trial/config" XDG_CACHE_HOME="$trial/cache" \
  "$trial/package/usr/bin/tonton"
```

Replace the example package path with the actual downloaded prerelease path.
This launches the extracted executable rather than installing or upgrading
anything. Keep the temporary directory for restart/resume tests; use the same
command with the same directory on a second launch. Tonton's usual settings
remain in the regular configuration location. Do not set a fake display or
null audio driver for the physical run.

## Linux desktop playback

1. Open a private prerelease package on Debian 13 with distro libmpv2 and
   GStreamer installed. Record OS, Wayland/X11, GPU, driver, and package/commit.
2. In Settings select Advanced (experimental), hardware Auto. Open a known
   HEVC Main10 1440p or 2160p H.264 video. Playback information must report
   actual decoder and renderer, not merely the selected preference. Use **Copy information** in that menu to copy the installed build, platform, renderer, source/output raster and counters without copying the video path or stream URL. If it
   reports Software, it is a software-decode result, not hardware success.
3. Play at least 5 minutes at native resolution, fullscreen and windowed.
   Minimize for 20 seconds with audio playing, restore, then pause and seek
   forward/backward. Verify picture and sound, no stuck/black frames, and
   record decoder/output drop counts separately from UI frame replacements.
4. Repeat with hardware Off; compare against VLC using the same file,
   display mode and device. Record visible smoothness, seek delay, CPU and
   memory, not a comparison of unlike test environments.

## Audio and subtitle device checks

- Switch embedded audio tracks while video is running; verify actual audible
  track, position continuity, stereo/multichannel behavior appropriate to the
  connected hardware. Attach an external audio file, then select original.
- Select a different connected audio output, such as built-in speakers and
  headphones, using the Advanced Audio output menu. Verify audible routing
  and returning to Default. Check disconnect/reconnect and device unavailable
  reporting. A virtual sink pass does not establish a physical route.
- Open an embedded and external styled ASS file, and SRT/VTT. Verify font,
  placement, timing, seek, fullscreen, and delay/encoding changes with the
  actual display. The original ASS styles should remain unless overridden.

## Local data and recovery

- Use a disposable removable folder containing test files; scan, disconnect
  only after safe OS unmount, refresh, and reconnect. Entries should remain
  visible as unavailable and become playable when the same source returns.
- Run a long playback session with repeated opens, seeks, track switches,
  pausing, minimizing/restoring and exit. Check that settings, playlist and
  resume state survive restart. Compare the same workflow in VLC.
- Test canceling a conversion with a disposable unsupported file. Confirm
  original bytes remain unchanged and no new copy is adopted after cancel.
- In Advanced playback, choose Save frame from Playback tools on a disposable
  video. Confirm the PNG captures the visible video/subtitles without player
  chrome, cancelling writes nothing, and an existing filename is not replaced.
- Record any unexpected behavior; do not mark a gate green on an unverified
  device. No stable package or release tag until all agreed gates pass.
