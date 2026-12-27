#!/bin/sh
# Development-tagged native package + private Weston software compositor.
# No installation, no user profile, no physical GPU/speaker claim.
set -eu
case "$#" in 1) ;; *) echo "usage: $0 dev-smoke.deb" >&2; exit 2;; esac
package=$(realpath "$1")
case "$(dpkg-deb -f "$package" Version)" in 0.1.6~dev*) ;; *) echo "Expected development package" >&2; exit 2;; esac
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/root" "$work/home" "$work/config" "$work/cache" "$work/runtime"
chmod 700 "$work/runtime"
dpkg-deb -x "$package" "$work/root"
export HOME="$work/home" XDG_CONFIG_HOME="$work/config" XDG_CACHE_HOME="$work/cache" XDG_RUNTIME_DIR="$work/runtime"
export TONTON_SMOKE_WORK="$work" LIBGL_ALWAYS_SOFTWARE=1
unset DISPLAY WAYLAND_DISPLAY
if [ -n "${TONTON_NATIVE_LONG_SOAK_MINUTES:-}" ]; then
  case "$TONTON_NATIVE_LONG_SOAK_MINUTES" in *[!0-9]*|'') exit 2;; esac
  [ "$TONTON_NATIVE_LONG_SOAK_MINUTES" -ge 1 ] && [ "$TONTON_NATIVE_LONG_SOAK_MINUTES" -le 40 ]
  marker="drawbox=x=iw*0.4:y=ih*0.4:w=iw*0.2:h=ih*0.2:color=red:t=fill:enable='eq(mod(floor(t/2),3),0)',drawbox=x=iw*0.4:y=ih*0.4:w=iw*0.2:h=ih*0.2:color=green:t=fill:enable='eq(mod(floor(t/2),3),1)',drawbox=x=iw*0.4:y=ih*0.4:w=iw*0.2:h=ih*0.2:color=blue:t=fill:enable='eq(mod(floor(t/2),3),2)'"
  ffmpeg -nostdin -loglevel error -f lavfi -i testsrc2=size=640x360:rate=24 -f lavfi -i anullsrc=r=48000:cl=5.1 -f lavfi -i anullsrc=r=48000:cl=stereo -map 0:v:0 -map 1:a:0 -map 2:a:0 -c:v libx264 -preset ultrafast -threads 2 -g 48 -c:a ac3 -vf "$marker" -t 30 "$work/soak.mkv"
else
  ffmpeg -nostdin -loglevel error -f lavfi -i testsrc2=size=320x180:rate=24 -t 12 -c:v libx264 -preset ultrafast -threads 2 "$work/sample.mp4"
fi
if [ "${TONTON_NATIVE_BENCH:-0}" = 1 ]; then
  ffmpeg -nostdin -loglevel error -f lavfi -i testsrc2=size=1280x720:rate=24 -t 15 -c:v libx264 -preset ultrafast -threads 2 "$work/benchmark.mp4"
fi
dbus-run-session -- sh -eu -c '
  weston --backend=headless --renderer=pixman --shell=desktop --socket=tonton-smoke --width=1280 --height=800 --idle-time=0 --no-config --log="$TONTON_SMOKE_WORK/weston.log" &
  wm=$!
  trap '"'"'kill "$wm" 2>/dev/null || true'"'"' EXIT
  for _ in $(seq 1 50); do
    [ ! -S "$XDG_RUNTIME_DIR/tonton-smoke" ] || break
    if ! kill -0 "$wm" 2>/dev/null; then cat "$TONTON_SMOKE_WORK/weston.log"; exit 1; fi
    sleep .2
  done
  test -S "$XDG_RUNTIME_DIR/tonton-smoke" || { cat "$TONTON_SMOKE_WORK/weston.log"; exit 1; }
  export WAYLAND_DISPLAY=tonton-smoke GDK_BACKEND=wayland
  export TONTON_NATIVE_SMOKE=1 TONTON_BACKEND=mpv TONTON_MPV_RENDERER=sw TONTON_MPV_NULL_AUDIO=1
  if [ -n "${TONTON_NATIVE_LONG_SOAK_MINUTES:-}" ]; then
    timeout "$((TONTON_NATIVE_LONG_SOAK_MINUTES*60+60))" "$TONTON_SMOKE_WORK/root/usr/bin/tonton" "$TONTON_SMOKE_WORK/soak.mkv" >"$TONTON_SMOKE_WORK/app.log" 2>&1 || { cat "$TONTON_SMOKE_WORK/app.log" "$TONTON_SMOKE_WORK/weston.log"; exit 1; }
    cat "$TONTON_SMOKE_WORK/app.log"
    grep -q "^NATIVE_SOAK_OK " "$TONTON_SMOKE_WORK/app.log"
  else
    timeout 25 "$TONTON_SMOKE_WORK/root/usr/bin/tonton" "$TONTON_SMOKE_WORK/sample.mp4" >"$TONTON_SMOKE_WORK/app.log" 2>&1 || { cat "$TONTON_SMOKE_WORK/app.log" "$TONTON_SMOKE_WORK/weston.log"; exit 1; }
    cat "$TONTON_SMOKE_WORK/app.log"
    grep -q "^NATIVE_SMOKE_OK libmpv " "$TONTON_SMOKE_WORK/app.log"
    echo "Wayland native playback/fullscreen transitions/close passed (software compositor)."
  fi
  test -s "$XDG_CONFIG_HOME/tonton/library.json"
  if [ "${TONTON_NATIVE_BENCH:-0}" = 1 ]; then
    for mode in notifications poll; do
      mkdir -p "$TONTON_SMOKE_WORK/config-$mode" "$TONTON_SMOKE_WORK/cache-$mode"
      poll=0
      [ "$mode" != poll ] || poll=1
      env XDG_CONFIG_HOME="$TONTON_SMOKE_WORK/config-$mode" XDG_CACHE_HOME="$TONTON_SMOKE_WORK/cache-$mode" TONTON_NATIVE_BENCHMARK=1 TONTON_NATIVE_SMOKE_POLL="$poll" timeout 30 "$TONTON_SMOKE_WORK/root/usr/bin/tonton" "$TONTON_SMOKE_WORK/benchmark.mp4" >"$TONTON_SMOKE_WORK/bench-$mode.log" 2>&1 || { cat "$TONTON_SMOKE_WORK/bench-$mode.log"; exit 1; }
      cat "$TONTON_SMOKE_WORK/bench-$mode.log"
      grep -q "^NATIVE_BENCHMARK_OK " "$TONTON_SMOKE_WORK/bench-$mode.log"
    done
  fi
'
