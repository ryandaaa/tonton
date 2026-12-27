#!/bin/sh
# Generate original disposable playback fixtures for physical testing.
# No external downloads, no installation, no changes to existing files.
set -eu
if [ "$#" -ne 1 ]; then
    echo "Usage: sh native/scripts/device-fixtures.sh NEW_DIRECTORY" >&2
    exit 2
fi
command -v ffmpeg >/dev/null || { echo "FFmpeg is required." >&2; exit 1; }
command -v ffprobe >/dev/null || { echo "FFprobe is required." >&2; exit 1; }
command -v sha256sum >/dev/null || { echo "sha256sum is required." >&2; exit 1; }
umask 077
dest=$1
mkdir -- "$dest" || { echo "Choose a new, non-existing directory." >&2; exit 1; }
cd "$dest"
marker="drawbox=x=iw*0.4:y=ih*0.4:w=iw*0.2:h=ih*0.2:color=red:t=fill:enable='eq(mod(floor(t/2),3),0)',drawbox=x=iw*0.4:y=ih*0.4:w=iw*0.2:h=ih*0.2:color=green:t=fill:enable='eq(mod(floor(t/2),3),1)',drawbox=x=iw*0.4:y=ih*0.4:w=iw*0.2:h=ih*0.2:color=blue:t=fill:enable='eq(mod(floor(t/2),3),2)'"
cat > embedded-marker.ass <<'ASS'
[Script Info]
ScriptType: v4.00+
PlayResX: 1280
PlayResY: 720
[V4+ Styles]
Format: Name,Fontname,Fontsize,PrimaryColour,SecondaryColour,OutlineColour,BackColour,Bold,Italic,Underline,StrikeOut,ScaleX,ScaleY,Spacing,Angle,BorderStyle,Outline,Shadow,Alignment,MarginL,MarginR,MarginV,Encoding
Style: Test,DejaVu Sans,44,&H0000FF00,&H0000FF00,&H00000000,&H00000000,-1,0,0,0,100,100,0,0,1,2,0,8,20,20,20,1
[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
Dialogue: 0,0:00:01.00,0:00:05.00,Test,,0,0,0,,{\pos(640,100)}Green styled subtitle marker
Dialogue: 0,0:00:08.00,0:00:13.00,Test,,0,0,0,,{\pos(640,100)}Second styled subtitle
ASS
cat > external-marker.srt <<'SRT'
1
00:00:02,000 --> 00:00:06,000
External subtitle marker

2
00:00:09,000 --> 00:00:14,000
Second external subtitle
SRT
echo "Generating multi-track H.264 + ASS video..."
ffmpeg -nostdin -loglevel error   -f lavfi -i testsrc2=size=1280x720:rate=24   -f lavfi -i sine=frequency=431:sample_rate=48000   -f lavfi -i sine=frequency=997:sample_rate=48000   -i embedded-marker.ass   -map 0:v:0 -map 1:a:0 -map 2:a:0 -map 3:s:0   -c:v libx264 -preset ultrafast -threads 2 -g 48 -pix_fmt yuv420p -vf "$marker"   -c:a:0 aac -ac:a:0 2 -c:a:1 ac3 -ac:a:1 6 -c:s ass   -metadata:s:a:0 title='Marker A (stereo)' -metadata:s:a:0 language=eng   -metadata:s:a:1 title='Marker B (5.1)' -metadata:s:a:1 language=ind   -metadata:s:s:0 title='Styled green marker' -t 30 track-check.mkv
echo "Generating external audio marker..."
ffmpeg -nostdin -loglevel error -f lavfi -i sine=frequency=1673:sample_rate=48000 -af volume=0.35 -t 30 -c:a pcm_s16le external-marker.wav
echo "Generating 4K H.264 sample..."
ffmpeg -nostdin -loglevel error -f lavfi -i testsrc2=size=3840x2160:rate=24 -vf "$marker" -t 15 -c:v libx264 -preset ultrafast -threads 4 -g 48 -pix_fmt yuv420p -movflags +faststart uhd-h264.mp4
if ffmpeg -hide_banner -encoders 2>/dev/null | grep -q 'libx265'; then
    echo "Generating 1440p 10-bit HEVC sample..."
    ffmpeg -nostdin -loglevel error -f lavfi -i testsrc2=size=2560x1440:rate=24 -vf "$marker" -t 8 -c:v libx265 -preset ultrafast -threads 2 -x265-params pools=1:frame-threads=1:log-level=error -pix_fmt yuv420p10le hevc-main10.mkv
else
    echo "libx265 missing; HEVC sample not generated. Use an authorized local HEVC sample."
fi
cat > READ-ME.txt <<'TXT'
Tonton physical device check (synthetic fixtures only)

Before playing the audio markers, start with low speaker/headphone volume.
They are simple test tones, not music.

Track-check:
* Open track-check.mkv in Advanced playback. The square cycles red, green,
  blue every two seconds. Marker A and B are distinct audio tones; B
  reports six channels. Switch tracks while the video plays. Add
  external-marker.wav, then restore the original audio. Try another
  connected output and return to Default.
* Embedded ASS should show a green styled line near the top at 1–5s
  and 8–13s. Attach external-marker.srt and verify its ordinary subtitle
  timing/appearance and backward seek; try embedded-marker.ass as an external styled subtitle. Original ASS styling should
  remain unless you explicitly override it.
* Try pause, seek, fullscreen, minimize/restore, and Save frame.

Resolution:
* Open uhd-h264.mp4 (3840×2160) and optional hevc-main10.mkv (2560×1440,
  HEVC 10-bit). Set Advanced hardware Auto and Full display as appropriate.
  Playback information should report the actual decoder and output raster.
  Software is not proof of hardware acceleration.
* These short clips are quick acceptance fixtures, not a full long-run
  benchmark. Use additional authorized local videos for sustained playback.
* Compare with VLC on the exact same device, file and display/quality.

After the checks, run sha256sum -c SHA256SUMS in this folder to verify the
original fixture bytes are unchanged. The files are independently generated
test material. Remove the disposable directory only when you no longer need it.
TXT
sha256sum track-check.mkv external-marker.wav external-marker.srt embedded-marker.ass uhd-h264.mp4 > SHA256SUMS
if [ -f hevc-main10.mkv ]; then sha256sum hevc-main10.mkv >> SHA256SUMS; fi
printf '\nFixtures ready in %s\n' "$(pwd)"
for f in track-check.mkv uhd-h264.mp4 hevc-main10.mkv; do
    [ -f "$f" ] || continue
    echo "$f"
    ffprobe -v error -show_entries stream=codec_name,width,height,pix_fmt,channels -of compact=p=0:nk=0 "$f"
done
