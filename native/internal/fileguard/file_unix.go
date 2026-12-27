//go:build unix

package fileguard

import (
	"os"
	"syscall"
)

func openLibraryRegular(root *os.Root, name string) (*os.File, error) {
	return root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
}
