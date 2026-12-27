# tonton

[Native desktop app 0.1.1](native/README.md) • [Build package](native/packaging/debian.sh)

![Native desktop](native/docs/home.jpg)

Build from the native directory with Go 1.27.3. Run `sh packaging/debian.sh` on Debian 13 amd64. The release is an early local player. See [scope and tests](native/README.md) for differences from the HTML study.

## Earlier design prototype



An interactive design prototype for a personal video player. The planned desktop app uses MyGo Native and libmpv. This study remains available for comparison.

![Home](docs/home.jpg)

Open [mockup/index.html](mockup/index.html) locally after downloading the repository. The preview loads Lucide and sample stills from external hosts. Some hosts may block hotlinking. Image credits and original links are in [sources.json](mockup/sources.json). Film artwork belongs to its respective rights holders.

Select a title for the details panel. Use + to try a local file, a folder or a direct media URL. Local files stay in the browser. Sample titles simulate playback using still images. Changes last for this session. Telegram is illustrative. HLS and codecs depend on browser support. Online metadata matching is planned.

[Details](docs/details.jpg) / [Player](docs/player.jpg) / [Light theme](docs/light.jpg) / [Mobile](docs/mobile.jpg)

## V3 gallery

[Movies](docs/v3-movies.jpg) / [TV Shows](docs/v3-shows.jpg) / [Playlists](docs/v3-playlists.jpg) / [History](docs/v3-history.jpg) / [My List](docs/v3-list.jpg) / [Folders](docs/v3-folders.jpg) / [Settings](docs/v3-settings.jpg) / [Picker](docs/v3-picker.jpg) / [Mobile](docs/v3-mobile.jpg) / [Light](docs/v3-light.jpg)

The demo uses a selection of episode records from [TVmaze](https://www.tvmaze.com/) under [CC BY-SA](https://creativecommons.org/licenses/by-sa/4.0/). Adapted episode metadata is shared under the same license. See the individual episode URLs in the mockup. Stills remain the property of their owners. Anton and Onest licenses accompany the fonts.
