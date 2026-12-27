# Native source layout

The native application is a Go module. The root `main.go` is only the command entry point; run it with `go run .` from the repository root. Packaging and the embedded assets remain completely offline.

- `app/`: window lifecycle, application state and native UI composition. The `view*.go` files cover shell, library, details, overlays, player and reusable controls. The `library_*`, `playback_*`, `state_*` and `thumbnail_*` files contain the corresponding workflows. The engine bindings and window orchestration remain in this package because they share playback ownership and private state.
- `subtitle/`: local subtitle decoding, cue parsing and the indexed timeline. Independent of UI and media engines.
- `fileguard/`: bounded local-file reads, atomic cache writes, selected-root identity and platform-specific filesystem adapters. Independent of UI and library state.
- `assets/`: embedded original font assets and registration; their distribution licenses are retained beside them.

Go's white-box tests live alongside their packages, allowing tests to cover private state without exposing production-only test APIs. Media integration tests stay with the app because they exercise native rendering, engine callbacks and state together. Run `go test -mod=readonly ./...` from the repository root to discover all packages. The development media gates use `./internal/app` directly.

The existing `packaging/`, `scripts/`, `benchmarks/`, `docs/`, `licenses/` and `prototype/` directories at the module root retain their previous roles. The repository's HTML design study is separate from the application.
