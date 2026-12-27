//go:build linux || darwin || freebsd || openbsd || netbsd || dragonfly

package fileguard

import (
	"fmt"
	"os"
	"syscall"
)

func PhysicalFileIdentity(info os.FileInfo) string {
	if s, ok := info.Sys().(*syscall.Stat_t); ok {
		return fmt.Sprintf("%d:%d", s.Dev, s.Ino)
	}
	return ""
}
func physicalRootIdentity(_ *os.File, info os.FileInfo) string {
	if id := PhysicalFileIdentity(info); id != "" {
		return "unix:" + id
	}
	return ""
}
