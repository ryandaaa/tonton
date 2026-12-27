#!/bin/sh
# Run from the repository root; apt install pulseaudio pulseaudio-utils util-linux first.
# Compile under the CI owner; run as an unprivileged user if container root.
set -eu
work=$(mktemp -d /tmp/tonton-pcm.XXXXXXXX)
trap 'rm -rf "$work"' EXIT HUP INT TERM
mkdir "$work/pa" "$work/home" "$work/cache" "$work/config" "$work/runtime"
chmod 700 "$work/runtime"
CGO_ENABLED=0 go test -mod=readonly -c -o "$work/tonton-pcm.test" ./internal/app
if [ "$(id -u)" = 0 ]; then
    chown -R nobody:nogroup "$work"
    runuser -u nobody -- env HOME="$work/home" XDG_CACHE_HOME="$work/cache" XDG_CONFIG_HOME="$work/config" XDG_RUNTIME_DIR="$work/runtime" TONTON_PULSE_PCM_TEST=1 TONTON_PULSE_TEST_DIR="$work/pa" TONTON_MPV_NULL_AUDIO="" "$work/tonton-pcm.test" -test.run '^TestAudioOutputPCM$' -test.v -test.timeout=90s
else
    HOME="$work/home" XDG_CACHE_HOME="$work/cache" XDG_CONFIG_HOME="$work/config" XDG_RUNTIME_DIR="$work/runtime" TONTON_PULSE_PCM_TEST=1 TONTON_PULSE_TEST_DIR="$work/pa" TONTON_MPV_NULL_AUDIO="" "$work/tonton-pcm.test" -test.run '^TestAudioOutputPCM$' -test.v -test.timeout=90s
fi
