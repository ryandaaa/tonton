//go:build !linux

package main

type desktopMedia struct{}

func (a *app) startDesktopMedia()   {}
func (a *app) desktopMediaChanged() {}
func (a *app) closeDesktopMedia()   {}
