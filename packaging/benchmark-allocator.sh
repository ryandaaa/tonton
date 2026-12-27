#!/bin/sh
# Diagnostic benchmark only, private compositor and original local fixture.
set -eu
[ "$#" -eq 1 ]
package=$(realpath "$1")
case "$(dpkg-deb -f "$package" Version)" in 0.1.6~dev*) ;; *) exit 2;; esac
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/root" "$work/home" "$work/runtime"
chmod 700 "$work/runtime"
dpkg-deb -x "$package" "$work/root"
export HOME="$work/home" XDG_RUNTIME_DIR="$work/runtime" TONTON_ALLOCATOR_WORK="$work" LIBGL_ALWAYS_SOFTWARE=1
unset DISPLAY WAYLAND_DISPLAY
marker="drawbox=x=iw*0.4:y=ih*0.4:w=iw*0.2:h=ih*0.2:color=red:t=fill:enable='eq(mod(floor(t/2),3),0)',drawbox=x=iw*0.4:y=ih*0.4:w=iw*0.2:h=ih*0.2:color=green:t=fill:enable='eq(mod(floor(t/2),3),1)',drawbox=x=iw*0.4:y=ih*0.4:w=iw*0.2:h=ih*0.2:color=blue:t=fill:enable='eq(mod(floor(t/2),3),2)'"
ffmpeg -nostdin -loglevel error -f lavfi -i testsrc2=size=640x360:rate=24 -f lavfi -i anullsrc=r=48000:cl=5.1 -f lavfi -i anullsrc=r=48000:cl=stereo -map 0:v:0 -map 1:a:0 -map 2:a:0 -c:v libx264 -preset ultrafast -threads 2 -g 48 -c:a ac3 -vf "$marker" -t 30 "$work/allocator.mkv"
dbus-run-session -- sh -eu -c '
  weston --backend=headless --renderer=pixman --shell=desktop --socket=tonton-allocator --width=1280 --height=800 --idle-time=0 --no-config --log="$TONTON_ALLOCATOR_WORK/weston.log" &
  wm=$!
  trap '"'"'kill "$wm" 2>/dev/null || true'"'"' EXIT
  for _ in $(seq 1 50); do
    [ ! -S "$XDG_RUNTIME_DIR/tonton-allocator" ] || break
    if ! kill -0 "$wm" 2>/dev/null; then cat "$TONTON_ALLOCATOR_WORK/weston.log"; exit 1; fi
    sleep .2
  done
  test -S "$XDG_RUNTIME_DIR/tonton-allocator" || { cat "$TONTON_ALLOCATOR_WORK/weston.log"; exit 1; }
  export WAYLAND_DISPLAY=tonton-allocator GDK_BACKEND=wayland TONTON_NATIVE_SMOKE=1 TONTON_BACKEND=mpv TONTON_MPV_RENDERER=sw TONTON_MPV_NULL_AUDIO=1
  failed=0
  for mode in reopen-only reopen-resize; do
    mkdir -p "$TONTON_ALLOCATOR_WORK/config-$mode" "$TONTON_ALLOCATOR_WORK/cache-$mode"
    env XDG_CONFIG_HOME="$TONTON_ALLOCATOR_WORK/config-$mode" XDG_CACHE_HOME="$TONTON_ALLOCATOR_WORK/cache-$mode" TONTON_NATIVE_ALLOCATOR_BENCH="$mode" timeout 340 "$TONTON_ALLOCATOR_WORK/root/usr/bin/tonton" "$TONTON_ALLOCATOR_WORK/allocator.mkv" >"$TONTON_ALLOCATOR_WORK/$mode.log" 2>&1 || failed=1
    cat "$TONTON_ALLOCATOR_WORK/$mode.log"
    grep -q "^ALLOCATOR_BENCH_RESULT " "$TONTON_ALLOCATOR_WORK/$mode.log" || failed=1
  done
  [ "$failed" -eq 0 ] || { cat "$TONTON_ALLOCATOR_WORK/weston.log"; exit 1; }
'
