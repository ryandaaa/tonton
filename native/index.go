package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type libraryIndex struct {
	Version int
	Items   map[string]film
	Paths   []string
}

// withinSource also handles explicit file sources and avoids prefix collisions.
func withinSource(path string, roots, files []string) bool {
	if slices.Contains(files, path) {
		return true
	}
	for _, root := range roots {
		rel, err := filepath.Rel(root, path)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func (a *app) loadIndex() {
	if a.dir == "" {
		return
	}
	b, err := os.ReadFile(filepath.Join(a.dir, "index.json"))
	if err != nil || len(b) > 32<<20 {
		return
	}
	var index libraryIndex
	if json.Unmarshal(b, &index) != nil || index.Version != 1 {
		return
	}
	for _, path := range index.Paths {
		if f, ok := index.Items[path]; ok && withinSource(path, a.Roots, a.Files) {
			a.items[path] = f
			a.paths = add(a.paths, path)
		}
	}
}

func (a *app) saveIndex() error {
	if a.dir == "" {
		return nil
	}
	b, err := json.Marshal(libraryIndex{Version: 1, Items: a.items, Paths: a.paths})
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(a.dir, "index-*.tmp")
	if err != nil {
		return err
	}
	path := f.Name()
	defer os.Remove(path)
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(path, filepath.Join(a.dir, "index.json"))
}
