# Future Telegram video source (research only)

Not part of the 0.1.6 stable release gate. The owner asked whether progressive Telegram video playback is possible and whether existing open-source projects provide a starting point. No Telegram account or media was accessed.

## References

- [TMPlayer](https://github.com/dracu-lah/TMPlayer): GPL-3.0 cross-platform Telegram player (desktop mpv, mobile Media3); useful product and progressive playback reference.
- [tgstream](https://github.com/Soupboy006/tgstream): MIT-licensed Go proof of Telegram media streaming with HTTP byte ranges. Review the source, dependencies, permission model and license notices before adopting code.
- [Telegramedia](https://github.com/kernoeb/telegramedia): GPL-3.0 Android app combining TDLib, libmpv and a local streaming server. Architecture reference, not a proposal to copy GPL code into a repository without a compatible declared license.
- TDLib: [downloadFile](https://core.telegram.org/tdlib/docs/classtd_1_1td__api_1_1download_file.html), [localFile](https://core.telegram.org/tdlib/docs/classtd_1_1td__api_1_1local_file.html), [getFileDownloadedPrefixSize](https://core.telegram.org/tdlib/docs/classtd_1_1td__api_1_1get_file_downloaded_prefix_size.html).

Nada already has a local TDLib login, channel selection, metadata/indexing, complete-file playback and cache controls. Tonton can reuse that experience, but not share or export an existing authenticated session without the user's explicit connection flow.

## Proposed path

1. Reuse the login/source UI and private configuration pattern; index only user-selected, accessible chats. Start with original/user-authorized local test videos and a disposable account, not a public media source.
2. Build a loopback-only, per-session authenticated byte-range adapter with bounded reads, cancellations, strict response lengths and no public share URLs. Download only requested data and retain a bounded local cache. TDLib's reported total downloaded bytes are not proof that a particular range is ready: verify the downloaded prefix at the requested offset before reading.
3. Use the existing Advanced player to request bytes from the local adapter; support seek, cancellation, EOF, audio/subtitle tracks and a visible buffering state. Some MP4/MKV files require container metadata near the end, so test tail ranges and non-sequential reads, not merely first-frame playback.
4. Test synthetic video fixtures with delayed ranges, interrupted downloads, repeated seeks, stale session/file IDs and removable cache. Then validate actual Telegram transfers using explicitly authorized media and user sign-in. Treat full-file fallback and offline download as separate choices.

Avoid joining channels automatically, deleting chat media, exposing credentials, or streaming material the owner has not authorized. Do not claim support based on README features alone. Verify the capability independently before including it in a stable release.

## Generic HTTP prerequisite verified

The 0.1.6 development suite now has a real controlled progressive HTTP
test (`playback_progressive_test.go`) independent of Telegram. A synthetic
30 MB MP4 produces actual picture and low-latency distant seeks with only
a small portion of the file transferred in both engines. Tests also cover
an MP4 with its metadata index near the end, which requires a tail byte
request before decoding, and closing a stalled Advanced stream before
opening a local video. This increases confidence in a future authenticated
loopback range adapter, but does not establish Telegram client/TDLib
behavior, server limits, private-channel access, or user credentials.
