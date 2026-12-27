package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Persist only immutable identity strings; no lazy OS FileInfo is stored in
// the index. A resolved path alone catches symlink retargeting; on supported
// hosts the directory's physical signature also catches unmount/replacement
// at exactly the same logical path.
type libraryRootRecord struct {
	Resolved string
	Physical string
}

func sourcePathEqual(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	rel, err := filepath.Rel(a, b)
	return err == nil && rel == "."
}
func pathWithinRoot(root, path string) bool {
	if !filepath.IsAbs(root) || !filepath.IsAbs(path) {
		return false
	}
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
func (old libraryRootRecord) matches(now libraryRootRecord) bool {
	return (old.Resolved == "" || sourcePathEqual(old.Resolved, now.Resolved)) &&
		(old.Physical == "" || old.Physical == now.Physical)
}

func currentLibraryRoot(path string) (libraryRootRecord, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return libraryRootRecord{}, err
	}
	resolved, err = filepath.Abs(resolved)
	if err != nil {
		return libraryRootRecord{}, err
	}
	root, err := os.OpenRoot(resolved)
	if err != nil {
		return libraryRootRecord{}, err
	}
	defer root.Close()
	f, err := root.Open(".")
	if err != nil {
		return libraryRootRecord{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.IsDir() {
		return libraryRootRecord{}, errors.New("library source is not an available folder")
	}
	sig := physicalRootIdentity(f, info)
	current, err := filepath.EvalSymlinks(path)
	if err != nil || !sourcePathEqual(resolved, current) {
		return libraryRootRecord{}, errors.New("library source changed while resolving")
	}
	// Open the named directory again through a rooted handle instead of
	// os.Stat's potentially lazy path identity on Windows.
	fresh, err := os.OpenRoot(current)
	if err != nil {
		return libraryRootRecord{}, err
	}
	defer fresh.Close()
	check, err := fresh.Stat(".")
	if err != nil || !os.SameFile(info, check) {
		return libraryRootRecord{}, errors.New("library source changed while opening")
	}
	return libraryRootRecord{Resolved: resolved, Physical: sig}, nil
}
