#!/bin/sh
# Run from native/; apt install pulseaudio pulseaudio-utils util-linux first.
# Compile under the CI owner; run as an unprivileged user if container root.
set -eu
work=$(mktemp -d /tmp/tonton-pcm.XXXXXXXX)
trap 'rm -rf "$work"' EXIT HUP INT TERM
mkdir "$work/pa"
CGO_ENABLED=0 go test -mod=readonly -c -o "$work/tonton-pcm.test" .
if [ "$(id -u)" = 0 ]; then
    chown -R nobody:nogroup "$work"
    runuser -u nobody -- env TONTON_PULSE_PCM_TEST=1 TONTON_PULSE_TEST_DIR="$work/pa" TONTON_MPV_NULL_AUDIO="" "$work/tonton-pcm.test" -test.run '^TestAudioOutputPCM$' -test.v -test.timeout=90s
else
    TONTON_PULSE_PCM_TEST=1 TONTON_PULSE_TEST_DIR="$work/pa" TONTON_MPV_NULL_AUDIO="" "$work/tonton-pcm.test" -test.run '^TestAudioOutputPCM$' -test.v -test.timeout=90s
fi
