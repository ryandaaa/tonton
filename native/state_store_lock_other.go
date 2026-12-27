//go:build !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly && !windows

package main

import (
	"errors"
	"os"
)

func stateReadFlags() int { return os.O_RDONLY }
func lockStateFile(*os.File) error {
	return errors.New("Safe concurrent library settings writes are unavailable on this platform.")
}
func syncStateDirectory(*os.Root) error { return errors.New("directory sync unavailable") }
