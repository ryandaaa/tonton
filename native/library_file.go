package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
)

var errLibraryFileTooLarge = errors.New("library file exceeds size limit")
var errLibraryFileChanged = errors.New("library file changed while reading")

func sameVideoFile(a, b os.FileInfo) bool {
	return a != nil && b != nil && a.Mode() == b.Mode() &&
		a.Size() == b.Size() && a.ModTime().Equal(b.ModTime()) && os.SameFile(a, b)
}

// Bound reads before allocation, refuse final symlinks/special files, and
// compare handle-derived signatures before and after. Holding the parent
// avoids a path retarget during the read. Unix open is nonblocking to avoid
// hanging if a FIFO is substituted after Lstat.
func readLibraryFile(path string, limit int64) ([]byte, error) {
	if path == "" || limit < 0 {
		return nil, os.ErrInvalid
	}
	abs, e := filepath.Abs(path)
	if e != nil {
		return nil, e
	}
	root, e := os.OpenRoot(filepath.Dir(abs))
	if e != nil {
		return nil, e
	}
	defer root.Close()
	return readLibraryRelative(root, filepath.Base(abs), limit)
}

func readLibraryRelative(root *os.Root, name string, limit int64) ([]byte, error) {
	if root == nil || !filepath.IsLocal(name) || limit < 0 {
		return nil, os.ErrInvalid
	}
	before, e := root.Lstat(name)
	if e != nil {
		return nil, e
	}
	if !before.Mode().IsRegular() || before.Size() < 0 {
		return nil, os.ErrInvalid
	}
	if before.Size() > limit {
		return nil, errLibraryFileTooLarge
	}
	f, e := openLibraryRegular(root, name)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	opened, e := f.Stat()
	if e != nil {
		return nil, e
	}
	current, e := root.Lstat(name)
	if e != nil {
		return nil, e
	}
	if !opened.Mode().IsRegular() || !sameVideoFile(before, opened) || !sameVideoFile(opened, current) {
		return nil, errLibraryFileChanged
	}
	b, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e != nil {
		return nil, e
	}
	if int64(len(b)) > limit {
		return nil, errLibraryFileTooLarge
	}
	after, e := f.Stat()
	if e != nil {
		return nil, e
	}
	current, e = root.Lstat(name)
	if e != nil {
		return nil, e
	}
	if int64(len(b)) != after.Size() || !sameVideoFile(before, after) || !sameVideoFile(after, current) {
		return nil, errLibraryFileChanged
	}
	return b, nil
}

// Read sidecar artwork relative to the trusted selected directory handle,
// rather than opening its possibly rearranged parent by pathname.
func readIndexedLibraryFile(rootPath string, trust libraryRootRecord, logical string, limit int64) ([]byte, error) {
	now, rel, err := resolveLibraryDescendant(rootPath, trust, logical)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(now.Resolved)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	handle, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	info, err := handle.Stat()
	if err != nil || !info.IsDir() {
		handle.Close()
		return nil, errLibraryFileChanged
	}
	physical := physicalRootIdentity(handle, info)
	handle.Close()
	if now.Physical != "" && physical != now.Physical {
		return nil, errLibraryFileChanged
	}
	data, err := readLibraryRelative(root, rel, limit)
	if err != nil {
		return nil, err
	}
	if !trustedLibraryDescendant(rootPath, now, logical) {
		return nil, errLibraryFileChanged
	}
	return data, nil
}

// Atomic private replacement for disposable index/art data. Do not replace
// a special file or symlink posing as an existing cache destination.
func writeLibraryFile(path string, b []byte) error {
	dir := filepath.Dir(path)
	if info, e := os.Lstat(dir); e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("unsafe library cache directory")
	}
	if info, e := os.Lstat(path); e == nil && !info.Mode().IsRegular() {
		return errors.New("unsafe library cache destination")
	} else if e != nil && !os.IsNotExist(e) {
		return e
	}
	f, e := os.CreateTemp(dir, ".library-*.tmp")
	if e != nil {
		return e
	}
	temp := f.Name()
	defer os.Remove(temp)
	if e = f.Chmod(0600); e == nil {
		_, e = f.Write(b)
	}
	if e == nil {
		e = f.Sync()
	}
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		return e
	}
	if e = os.Rename(temp, path); e != nil {
		return e
	}
	return syncLibraryDirectory(dir)
}
