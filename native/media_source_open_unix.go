//go:build unix

package main

import (
	"os"
	"syscall"
)

func openMediaSourceFile(path string) (*os.File, error) {
	// Do not let a raced regular-file-to-FIFO replacement block the UI
	// or the conversion worker waiting for a writer. f.Stat still rejects
	// any actual file type other than a regular file.
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
