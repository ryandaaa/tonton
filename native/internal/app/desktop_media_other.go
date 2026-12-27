//go:build !linux

package app

type desktopMedia struct{}

func (a *app) startDesktopMedia()   {}
func (a *app) desktopMediaChanged() {}
func (a *app) closeDesktopMedia()   {}
