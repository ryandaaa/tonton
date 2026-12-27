#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
out=dist
# This development branch must not produce a binary masquerading as
# the old stable package or the not-yet-authorized 0.1.6 release.
version=0.1.6~dev
if [ -n "${TONTON_DEV_VERSION:-}" ]; then
  # Prerelease test packages cannot masquerade as the stable 0.1.6.
  case "$TONTON_DEV_VERSION" in
    0.1.6~dev*) version="$TONTON_DEV_VERSION" ;;
    *) echo "TONTON_DEV_VERSION must start with 0.1.6~dev" >&2; exit 2 ;;
  esac
  case "$version" in *[!A-Za-z0-9.+~:-]*) echo "Invalid Debian version" >&2; exit 2;; esac
  dpkg --validate-version "$version"
fi
mkdir -p "$out"
tags=
if [ "${TONTON_NATIVE_SMOKE_BUILD:-0}" = 1 ]; then
  if [ -z "${TONTON_DEV_VERSION:-}" ]; then echo "Smoke hook is development-only" >&2; exit 2; fi
  tags=-tags=tonton_smoke
fi
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work"/DEBIAN "$work"/usr/bin "$work"/usr/share/doc/tonton
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build $tags -buildvcs=false -trimpath -ldflags="-s -w -X main.buildVersion=$version" -o "$work/usr/bin/tonton" .
install -Dm644 packaging/tonton.desktop "$work/usr/share/applications/tonton.desktop"
install -Dm644 packaging/tonton.svg "$work/usr/share/icons/hicolor/scalable/apps/tonton.svg"
cp README.md internal/assets/fonts/*OFL.txt "$work/usr/share/doc/tonton/"
cp -r licenses "$work/usr/share/doc/tonton/"
cat >"$work/DEBIAN/control" <<CONTROL
Package: tonton
Version: $version
Section: video
Priority: optional
Architecture: amd64
Maintainer: Tonton contributors <noreply@github.com>
Depends: libc6, libgtk-3-0t64 | libgtk-3-0, libepoxy0, libharfbuzz0b, libx11-6, libxkbcommon0, libfontconfig1, libgl1, libegl1, libasound2t64 | libasound2, libpulse0, ffmpeg, libgstreamer1.0-0, gstreamer1.0-plugins-base, gstreamer1.0-plugins-good, gstreamer1.0-libav, gstreamer1.0-pulseaudio
Recommends: xdg-desktop-portal, gstreamer1.0-plugins-bad, libmpv2
Description: Native video player for personal video collections
 Local library, playlists and stream playback in a desktop player.
CONTROL
dpkg-deb -Zgzip --root-owner-group --build "$work" "$out/tonton_${version}_amd64.deb"
