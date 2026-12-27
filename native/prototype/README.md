# Playback track prototype

This is an experiment against MyGo v0.11.1, not a production integration.

The patch exposes an optional interface to the Linux GStreamer playbin. The
fixture test creates an MKV with two audio streams and one SRT stream and
checks enumeration and selected property values.

In the headless test, playback sometimes reached the app exit path during
repeated switching while playing. The cause is not yet established. Ten
repeated selection checks passed while paused. Audible output and rendered
subtitles were not verified because the test environment has no sound device. It does not support external audio, styled
ASS, non-Linux platforms or persistent track preferences. Do not ship this
patch until those cases and synchronization are addressed.
