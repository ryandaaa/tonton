//go:build windows

package main

import (
	"errors"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

var stateLockFileEx = syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx")

func stateReadFlags() int { return os.O_RDONLY }
func lockStateFile(f *os.File) error {
	// LOCKFILE_EXCLUSIVE_LOCK | LOCKFILE_FAIL_IMMEDIATELY, first byte.
	var o syscall.Overlapped
	r, _, _ := stateLockFileEx.Call(f.Fd(), 3, 0, 1, 0, uintptr(unsafe.Pointer(&o)))
	runtime.KeepAlive(&o)
	runtime.KeepAlive(f)
	if r == 0 {
		return errors.New("Library settings are busy or cannot be locked. Try saving again.")
	}
	return nil // closing the handle releases the lock
}

// Windows does not support fsync on an ordinary opened directory. File
// contents are flushed and the replacement re-read and verified instead.
func syncStateDirectory(*os.Root) error { return nil }
