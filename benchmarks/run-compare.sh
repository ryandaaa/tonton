#!/usr/bin/env bash
# Requires Go, FFmpeg, libVLC 3.0, GStreamer and libmpv runtime packages.
# Generated silent test patterns only. Results are never release gates for
# physical hardware or whole-desktop VLC parity.
set -euo pipefail
cd "$(dirname "$0")/.."
out="$(realpath -m "${1:-./benchmark-results}")"
mode="${2:-playing}"
case "$mode" in playing|paused) ;; *) echo "Mode must be playing or paused" >&2; exit 2;; esac
mkdir -p "$out"
testbin="$(mktemp "$out/tonton-test.XXXXXXXX")"
trap 'rm -f "$testbin"' EXIT
go test -mod=readonly -c -o "$testbin" ./internal/app
marker="drawbox=x=iw*0.4:y=ih*0.4:w=iw*0.2:h=ih*0.2:color=red:t=fill:enable='eq(mod(floor(t/2),3),0)',drawbox=x=iw*0.4:y=ih*0.4:w=iw*0.2:h=ih*0.2:color=green:t=fill:enable='eq(mod(floor(t/2),3),1)',drawbox=x=iw*0.4:y=ih*0.4:w=iw*0.2:h=ih*0.2:color=blue:t=fill:enable='eq(mod(floor(t/2),3),2)'"
rc=0
for h in 720 1080; do
  w=$((h*16/9))
  fixture="$out/${h}p.mp4"
  if [ ! -f "$fixture" ]; then
    ffmpeg -nostdin -loglevel error -f lavfi -i "testsrc2=size=${w}x${h}:rate=24" -f lavfi -i 'anullsrc=r=48000:cl=stereo' -map 0:v:0 -map 1:a:0 -c:a aac -vf "$marker" -t 30 -pix_fmt yuv420p -c:v libx264 -threads 2 -g 48 -preset ultrafast "$fixture"
  fi
  sha256sum "$fixture"
  timeout 150 python3 benchmarks/libvlc_compare.py "$fixture" --mode "$mode" --width "$w" --height "$h" >"$out/${h}p-$mode-vlc.json" 2>"$out/${h}p-$mode-vlc.err" || rc=1
  for backend in system mpv; do
    env MEDIA_COMPARE_FIXTURE="$fixture" MEDIA_COMPARE_MODE="$mode" TONTON_BACKEND="$backend" TONTON_MPV_NULL_AUDIO=1 TONTON_MPV_RENDERER=sw timeout 150 "$testbin" -test.v -test.run '^TestPlaybackCompare$' >"$out/${h}p-$mode-$backend.log" 2>&1 || rc=1
  done
done
exit "$rc"
