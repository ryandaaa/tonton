//go:build !linux && !darwin && !windows && !freebsd && !openbsd && !netbsd && !dragonfly

package fileguard

import "os"

func PhysicalFileIdentity(os.FileInfo) string           { return "" }
func physicalRootIdentity(*os.File, os.FileInfo) string { return "" }
