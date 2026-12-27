#!/bin/sh
# Isolated native Wayland 3840x2160 virtual display. No host install, no
# real account/media, no hardware or physical display performance claim.
set -eu
[ "$#" -eq 1 ]
package=$(realpath "$1")
case "$(dpkg-deb -f "$package" Version)" in 0.1.6~dev*) ;; *) exit 2;; esac
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/root" "$work/home" "$work/runtime"
chmod 700 "$work/runtime"
dpkg-deb -x "$package" "$work/root"
export HOME="$work/home" XDG_RUNTIME_DIR="$work/runtime" TONTON_HIGHRES_WORK="$work" LIBGL_ALWAYS_SOFTWARE=1
unset DISPLAY WAYLAND_DISPLAY
marker="drawbox=x=iw*0.4:y=ih*0.4:w=iw*0.2:h=ih*0.2:color=red:t=fill:enable='eq(mod(floor(t/2),3),0)',drawbox=x=iw*0.4:y=ih*0.4:w=iw*0.2:h=ih*0.2:color=green:t=fill:enable='eq(mod(floor(t/2),3),1)',drawbox=x=iw*0.4:y=ih*0.4:w=iw*0.2:h=ih*0.2:color=blue:t=fill:enable='eq(mod(floor(t/2),3),2)'"
ffmpeg -nostdin -loglevel error -f lavfi -i testsrc2=size=3840x2160:rate=24 -vf "$marker" -t 24 -c:v libx264 -preset ultrafast -threads 4 -g 48 -pix_fmt yuv420p "$work/4k.mp4"
dbus-run-session -- sh -eu -c '
  weston --backend=headless --renderer=pixman --shell=desktop --socket=tonton-highres --width=3840 --height=2160 --idle-time=0 --no-config --log="$TONTON_HIGHRES_WORK/weston.log" &
  wm=$!
  trap '"'"'kill "$wm" 2>/dev/null || true'"'"' EXIT
  for _ in $(seq 1 50); do
    [ ! -S "$XDG_RUNTIME_DIR/tonton-highres" ] || break
    if ! kill -0 "$wm" 2>/dev/null; then cat "$TONTON_HIGHRES_WORK/weston.log"; exit 1; fi
    sleep .2
  done
  test -S "$XDG_RUNTIME_DIR/tonton-highres" || { cat "$TONTON_HIGHRES_WORK/weston.log"; exit 1; }
  export WAYLAND_DISPLAY=tonton-highres GDK_BACKEND=wayland TONTON_NATIVE_SMOKE=1 TONTON_BACKEND=mpv TONTON_MPV_RENDERER=sw TONTON_MPV_NULL_AUDIO=1
  failed=0
  for mode in auto full; do
    mkdir -p "$TONTON_HIGHRES_WORK/config-$mode" "$TONTON_HIGHRES_WORK/cache-$mode"
    env XDG_CONFIG_HOME="$TONTON_HIGHRES_WORK/config-$mode" XDG_CACHE_HOME="$TONTON_HIGHRES_WORK/cache-$mode" TONTON_NATIVE_HIGHRES_BENCH="$mode" timeout 90 "$TONTON_HIGHRES_WORK/root/usr/bin/tonton" "$TONTON_HIGHRES_WORK/4k.mp4" >"$TONTON_HIGHRES_WORK/$mode.log" 2>&1 || failed=1
    cat "$TONTON_HIGHRES_WORK/$mode.log"
    grep -q "^HIGHRES_BENCH_RESULT " "$TONTON_HIGHRES_WORK/$mode.log" || failed=1
  done
  # Same source and 1080p raster on a matching virtual display. This
  # separates the presentation/upscale cost from 4K source decode.
  kill "$wm" 2>/dev/null || true
  wait "$wm" 2>/dev/null || true
  weston --backend=headless --renderer=pixman --shell=desktop --socket=tonton-highres-1080 --width=1920 --height=1080 --idle-time=0 --no-config --log="$TONTON_HIGHRES_WORK/weston-1080.log" &
  wm=$!
  for _ in $(seq 1 50); do
    [ ! -S "$XDG_RUNTIME_DIR/tonton-highres-1080" ] || break
    if ! kill -0 "$wm" 2>/dev/null; then cat "$TONTON_HIGHRES_WORK/weston-1080.log"; exit 1; fi
    sleep .2
  done
  test -S "$XDG_RUNTIME_DIR/tonton-highres-1080" || { cat "$TONTON_HIGHRES_WORK/weston-1080.log"; exit 1; }
  export WAYLAND_DISPLAY=tonton-highres-1080
  mkdir -p "$TONTON_HIGHRES_WORK/config-auto1080" "$TONTON_HIGHRES_WORK/cache-auto1080"
  env XDG_CONFIG_HOME="$TONTON_HIGHRES_WORK/config-auto1080" XDG_CACHE_HOME="$TONTON_HIGHRES_WORK/cache-auto1080" TONTON_NATIVE_HIGHRES_BENCH=auto1080 timeout 90 "$TONTON_HIGHRES_WORK/root/usr/bin/tonton" "$TONTON_HIGHRES_WORK/4k.mp4" >"$TONTON_HIGHRES_WORK/auto1080.log" 2>&1 || failed=1
  cat "$TONTON_HIGHRES_WORK/auto1080.log"
  grep -q "^HIGHRES_BENCH_RESULT " "$TONTON_HIGHRES_WORK/auto1080.log" || failed=1
  [ "$failed" -eq 0 ] || { cat "$TONTON_HIGHRES_WORK/weston.log" "$TONTON_HIGHRES_WORK/weston-1080.log"; exit 1; }
'
