# Tonton

Native desktop video player from Rumpun Suite, built with Go and MyGo. No browser or WebView.

![Tonton native desktop](native/docs/home.jpg)

This branch contains the experimental 0.1.6 development build. The published stable release remains 0.1.5.

## Build and test

```sh
cd native
go test -mod=readonly ./...
sh packaging/debian.sh
```

See the [native application README](native/README.md), [source architecture](native/internal/README.md), and [release gates](native/docs/0.1.6-GATES.md).
