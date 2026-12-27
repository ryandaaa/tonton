//go:build !tonton_smoke || !linux || (!amd64 && !arm64)

package main

func (a *app) startWindowSmoke() {}
