//go:build !linux && !darwin && !freebsd && !netbsd && !openbsd && !dragonfly

package main

import "os"

// Live leases still use rooted identity and hard-link checks; don't sweep
// crash leftovers on platforms without the portable advisory lock.
const tempMediaSweepSupported = false

func lockTempMedia(f *os.File) error { return nil }
