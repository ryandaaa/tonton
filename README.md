# Tonton

Native desktop video player from Rumpun Suite, built with Go and MyGo. No browser or WebView.

![Tonton native desktop](native/docs/home.jpg)

## Build

Stable version **0.1.5**. On Debian 13 amd64, run:

```sh
cd native
go test ./...
sh packaging/debian.sh
```

See the [native application README](native/README.md) for dependencies, controls, and supported formats. Development of 0.1.6 is in [dev/playback-016](https://github.com/ryandaaa/tonton/tree/dev/playback-016).
