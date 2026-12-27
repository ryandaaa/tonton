//go:build unix

package fileguard

import "os"

func syncLibraryDirectory(path string) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}
