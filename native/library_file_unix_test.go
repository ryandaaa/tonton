//go:build linux || darwin

package main

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestLibraryFileFIFO016(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fifo")
	if e := syscall.Mkfifo(path, 0600); e != nil {
		t.Skip(e)
	}
	done := make(chan error, 1)
	go func() { _, e := readLibraryFile(path, 1024); done <- e }()
	select {
	case e := <-done:
		if e == nil {
			t.Fatal("FIFO read accepted")
		}
	case <-time.After(time.Second):
		t.Fatal("regular-only read blocked on FIFO")
	}
}
