#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
out=dist
mkdir -p "$out"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work"/DEBIAN "$work"/usr/bin "$work"/usr/share/doc/tonton
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -buildvcs=false -trimpath -ldflags="-s -w" -o "$work/usr/bin/tonton" .
install -Dm644 packaging/tonton.desktop "$work/usr/share/applications/tonton.desktop"
install -Dm644 packaging/tonton.svg "$work/usr/share/icons/hicolor/scalable/apps/tonton.svg"
cp README.md fonts/*OFL.txt "$work/usr/share/doc/tonton/"
cp -r licenses "$work/usr/share/doc/tonton/"
cat >"$work/DEBIAN/control" <<'CONTROL'
Package: tonton
Version: 0.1.4
Section: video
Priority: optional
Architecture: amd64
Maintainer: Tonton contributors <noreply@github.com>
Depends: libc6, libgtk-3-0t64 | libgtk-3-0, libepoxy0, libharfbuzz0b, libx11-6, libxkbcommon0, libfontconfig1, libgl1, libegl1, libasound2t64 | libasound2, libpulse0, ffmpeg, libgstreamer1.0-0, gstreamer1.0-plugins-base, gstreamer1.0-plugins-good, gstreamer1.0-libav, gstreamer1.0-pulseaudio
Recommends: xdg-desktop-portal, gstreamer1.0-plugins-bad
Description: Native video player for personal video collections
 Local library, playlists and stream playback in a desktop player.
CONTROL
dpkg-deb -Zgzip --root-owner-group --build "$work" "$out/tonton_0.1.4_amd64.deb"
