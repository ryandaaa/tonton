//go:build !tonton_smoke || !linux || (!amd64 && !arm64)

package app

func (a *app) startWindowSmoke() {}
