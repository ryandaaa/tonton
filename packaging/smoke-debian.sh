#!/bin/sh
# Development-only smoke. Extract a prerelease package, start an isolated
# X11 desktop, verify an actual native window, and close through the WM.
# Never installs the package or accesses the user's existing configuration.
set -eu
case "$#" in 1) ;; *) echo "usage: $0 path/to/dev.deb" >&2; exit 2;; esac
package=$(realpath "$1")
version=$(dpkg-deb -f "$package" Version)
case "$version" in 0.1.6~dev*) ;; *) echo "Expected development package" >&2; exit 2;; esac
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/root" "$work/home" "$work/config" "$work/cache" "$work/runtime"
chmod 700 "$work/runtime"
dpkg-deb -x "$package" "$work/root"
test -x "$work/root/usr/bin/tonton"
export HOME="$work/home" XDG_CONFIG_HOME="$work/config" XDG_CACHE_HOME="$work/cache" XDG_RUNTIME_DIR="$work/runtime"
export GDK_BACKEND=x11 LIBGL_ALWAYS_SOFTWARE=1
ffmpeg -nostdin -loglevel error -f lavfi -i testsrc2=size=320x180:rate=24 -t 12 -c:v libx264 -preset ultrafast -threads 2 "$work/sample.mp4"
export TONTON_SMOKE_WORK="$work"
dbus-run-session -- xvfb-run -a -s '-screen 0 1280x800x24' sh -eu -c '
  openbox >"$TONTON_SMOKE_WORK/wm.log" 2>&1 &
  wm=$!
  pid=""
  trap '"'"'[ -z "$pid" ] || kill "$pid" 2>/dev/null || true; kill "$wm" 2>/dev/null || true'"'"' EXIT
  "$TONTON_SMOKE_WORK/root/usr/bin/tonton" "$TONTON_SMOKE_WORK/sample.mp4" >"$TONTON_SMOKE_WORK/app.log" 2>&1 &
  pid=$!
  id=""
  for _ in $(seq 1 60); do
    if ! kill -0 "$pid" 2>/dev/null; then cat "$TONTON_SMOKE_WORK/app.log"; exit 1; fi
    id=$(xdotool search --onlyvisible --name "^tonton$" 2>/dev/null | head -1 || true)
    [ -z "$id" ] || break
    sleep .25
  done
  if [ -z "$id" ]; then cat "$TONTON_SMOKE_WORK/app.log"; exit 1; fi
  xdotool getwindowgeometry "$id"
  sleep 1
  xdotool windowactivate --sync "$id"
  xdotool key alt+F4
  for _ in $(seq 1 40); do
    if ! kill -0 "$pid" 2>/dev/null; then wait "$pid"; pid=""; break; fi
    sleep .25
  done
  if [ -n "$pid" ]; then cat "$TONTON_SMOKE_WORK/app.log"; exit 1; fi
  test -s "$XDG_CONFIG_HOME/tonton/library.json"
  echo "Native package window opened and closed; isolated settings saved."
  # The ordinary developer package has no automatic smoke hook. In the
  # tagged CI package, verify the real X11 clipboard using the same decoder
  # and a fresh profile. Headless Weston may lack a clipboard owner seat.
  if [ "${TONTON_NATIVE_SMOKE_BUILD:-0}" = 1 ]; then
    mkdir -p "$TONTON_SMOKE_WORK/config-clipboard" "$TONTON_SMOKE_WORK/cache-clipboard"
    env XDG_CONFIG_HOME="$TONTON_SMOKE_WORK/config-clipboard" XDG_CACHE_HOME="$TONTON_SMOKE_WORK/cache-clipboard" TONTON_NATIVE_SMOKE=1 TONTON_NATIVE_CLIPBOARD_SMOKE=1 TONTON_BACKEND=mpv TONTON_MPV_NULL_AUDIO=1 TONTON_MPV_RENDERER=sw timeout 25 "$TONTON_SMOKE_WORK/root/usr/bin/tonton" "$TONTON_SMOKE_WORK/sample.mp4" >"$TONTON_SMOKE_WORK/clipboard.log" 2>&1 || { cat "$TONTON_SMOKE_WORK/clipboard.log"; exit 1; }
    cat "$TONTON_SMOKE_WORK/clipboard.log"
    grep -q "^NATIVE_DIAGNOSTICS_CLIPBOARD_OK$" "$TONTON_SMOKE_WORK/clipboard.log"
    grep -q "^NATIVE_SMOKE_OK libmpv " "$TONTON_SMOKE_WORK/clipboard.log"
  fi
'
