package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIndexPersistenceAndSources(t *testing.T) {
	d := t.TempDir()
	root := filepath.Join(d, "movies")
	path := filepath.Join(root, "A.mkv")
	other := filepath.Join(d, "movies-old", "B.mkv")
	a := newApp(d)
	a.Roots = []string{root}
	a.items[path] = film{Name: "A", Seconds: 42}
	a.items[other] = film{Name: "B"}
	a.paths = []string{path, other}
	if err := a.saveIndex(); err != nil {
		t.Fatal(err)
	}
	a.save()
	b := newApp(d)
	if len(b.paths) != 1 || b.paths[0] != path || b.items[path].Seconds != 42 {
		t.Fatalf("loaded %#v", b.paths)
	}
	b.Roots = nil
	b.save()
	c := newApp(d)
	if len(c.paths) != 0 {
		t.Fatal("removed source retained")
	}
	if err := os.WriteFile(filepath.Join(d, "index.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	_ = newApp(d)
}
