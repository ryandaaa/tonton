package fileguard

import (
	"fmt"
	"os"
	"syscall"
)

// FileInfo does not expose a stable index until opening files on Windows.
// Ordinary incremental tracks use size/mtime/mode there; directories
// receive the actual physical identity of the already-open handle.
func PhysicalFileIdentity(os.FileInfo) string { return "" }
func physicalRootIdentity(f *os.File, _ os.FileInfo) string {
	var s syscall.ByHandleFileInformation
	if syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &s) == nil {
		return fmt.Sprintf("windows:%d:%d:%d", s.VolumeSerialNumber, s.FileIndexHigh, s.FileIndexLow)
	}
	return ""
}
