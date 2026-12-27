//go:build !unix

package fileguard

// Windows does not support os.File.Sync on directory handles.
func syncLibraryDirectory(string) error { return nil }
