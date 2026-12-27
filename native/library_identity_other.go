//go:build !linux && !darwin && !windows && !freebsd && !openbsd && !netbsd && !dragonfly

package main

import "os"

func physicalFileIdentity(os.FileInfo) string           { return "" }
func physicalRootIdentity(*os.File, os.FileInfo) string { return "" }
