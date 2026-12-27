package fileguard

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
type RootRecord struct {
	Resolved string
	Physical string
}

func SamePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	rel, err := filepath.Rel(a, b)
	return err == nil && rel == "."
}
func WithinRoot(root, path string) bool {
	if !filepath.IsAbs(root) || !filepath.IsAbs(path) {
		return false
	}
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}
func (old RootRecord) Matches(now RootRecord) bool {
	return (old.Resolved == "" || SamePath(old.Resolved, now.Resolved)) &&
		(old.Physical == "" || old.Physical == now.Physical)
}

func CurrentRoot(path string) (RootRecord, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return RootRecord{}, err
	}
	resolved, err = filepath.Abs(resolved)
	if err != nil {
		return RootRecord{}, err
	}
	root, err := os.OpenRoot(resolved)
	if err != nil {
		return RootRecord{}, err
	}
	defer root.Close()
	f, err := root.Open(".")
	if err != nil {
		return RootRecord{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.IsDir() {
		return RootRecord{}, errors.New("library source is not an available folder")
	}
	sig := physicalRootIdentity(f, info)
	current, err := filepath.EvalSymlinks(path)
	if err != nil || !SamePath(resolved, current) {
		return RootRecord{}, errors.New("library source changed while resolving")
	}
	// Open the named directory again through a rooted handle instead of
	// os.Stat's potentially lazy path identity on Windows.
	fresh, err := os.OpenRoot(current)
	if err != nil {
		return RootRecord{}, err
	}
	defer fresh.Close()
	check, err := fresh.Stat(".")
	if err != nil || !os.SameFile(info, check) {
		return RootRecord{}, errors.New("library source changed while opening")
	}
	return RootRecord{Resolved: resolved, Physical: sig}, nil
}

// Resolve a logical descendant against the user's selected directory.
// The selected root itself may be a symlink, but nested symlinks were never
// part of the inventory. Reject a directory rearrangement that changes the
// logical descendant's resolved location, even when the root is unchanged.
func resolveLibraryDescendant(root string, trust RootRecord, logical string) (RootRecord, string, error) {
	if !WithinRoot(root, logical) {
		return RootRecord{}, "", ErrFileChanged
	}
	rel, err := filepath.Rel(root, logical)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return RootRecord{}, "", ErrFileChanged
	}
	now, err := CurrentRoot(root)
	if err != nil || !trust.Matches(now) {
		return RootRecord{}, "", ErrFileChanged
	}
	actual, err := filepath.EvalSymlinks(logical)
	if err != nil {
		return RootRecord{}, "", ErrFileChanged
	}
	actual, err = filepath.Abs(actual)
	if err != nil || !SamePath(actual, filepath.Join(now.Resolved, rel)) {
		return RootRecord{}, "", ErrFileChanged
	}
	return now, rel, nil
}
func TrustedDescendant(root string, trust RootRecord, logical string) bool {
	_, _, err := resolveLibraryDescendant(root, trust, logical)
	return err == nil
}
