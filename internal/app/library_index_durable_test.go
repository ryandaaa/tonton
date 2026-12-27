package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"tonton/internal/fileguard"
)

func TestLibraryIndexVersionOneMigration016(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	key := filepath.Join(root, "Old.mkv")
	legacy := struct {
		Version int
		Items   map[string]film
		Paths   []string
	}{1, map[string]film{key: {Name: "Old", Seconds: 60}}, []string{key}}
	b, _ := json.Marshal(legacy)
	if e := os.WriteFile(filepath.Join(dir, "index.json"), b, 0600); e != nil {
		t.Fatal(e)
	}
	src := newLibrarySources([]string{root}, nil)
	fromDisk, e := readIndex(dir, src)
	if e != nil || len(fromDisk.Paths) != 1 || len(fromDisk.Signatures) != 0 {
		t.Fatal(fromDisk, e)
	}
	var s libraryScanner
	r := s.scan(context.Background(), src, fromDisk, dir, false)
	if r.err != nil || !slices.Equal(r.unavailable, []string{root}) || !slices.Equal(r.index.Paths, []string{key}) {
		t.Fatal("legacy empty mount pruned old records", r)
	}
	// Restore the original media candidate; an actual successful scan
	// obtains a trust fingerprint and can later persist v2.
	syntheticVideo(t, root, "Old.mkv")
	s.inspect = func(_ context.Context, k, path, dir string, i os.FileInfo) film {
		return film{Name: "Old", Seconds: 60, Stamp: i.ModTime().UnixNano()}
	}
	r = s.scan(context.Background(), src, fromDisk, dir, false)
	if r.err != nil || !r.changed || r.index.Roots[root].Resolved == "" {
		t.Fatal(r)
	}
	if e = writeIndex(dir, r.index); e != nil {
		t.Fatal(e)
	}
	data, e := os.ReadFile(filepath.Join(dir, "index.json"))
	if e != nil || !bytes.Contains(data, []byte(`"Version":2`)) || bytes.Contains(data, []byte(`"Items"`)) {
		t.Fatal("not v2 compact disk format", e)
	}
}

func TestLibraryIndexBoundedAtomic016(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	key := filepath.Join(root, "Movie.mkv")
	index := emptyLibraryIndex()
	index.Items[key] = film{Name: "Fixture", Seconds: 5}
	index.Paths = []string{key}
	if e := writeIndex(dir, index); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(dir, "index.json")
	old, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	if st, e := os.Stat(path); e != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0600 {
		t.Fatal("not private", st, e)
	}
	// Invalid replacement must leave existing bytes unchanged.
	bad := index
	bad.Paths = []string{key, key}
	if e := writeIndex(dir, bad); e == nil {
		t.Fatal("duplicate record written")
	}
	if actual, _ := os.ReadFile(path); !bytes.Equal(old, actual) {
		t.Fatal("invalid write damaged cache")
	}
	src := newLibrarySources([]string{root}, nil)
	for _, raw := range []string{
		`{"Version":2,"Entries":[{"Path":"../escape.mkv","Film":{"Name":"bad"}}]}`,
		`{"Version":2,"Roots":{},"Entries":[]}{`,
		`{"Version":2,"Roots":{}}`,
		`{"Version":999,"Entries":[]}`,
	} {
		if e := os.WriteFile(path, []byte(raw), 0600); e != nil {
			t.Fatal(e)
		}
		if _, e := readIndex(dir, src); e == nil {
			t.Fatal("invalid cache accepted", raw)
		}
	}
	// An oversized sparse cache is rejected before ReadAll.
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0600)
	if e != nil {
		t.Fatal(e)
	}
	if e = f.Truncate(maxLibraryIndexBytes + 1); e != nil {
		f.Close()
		t.Fatal(e)
	}
	f.Close()
	if _, e := readIndex(dir, src); !errors.Is(e, fileguard.ErrFileTooLarge) {
		t.Fatal("oversized cache", e)
	}
	if e := os.Remove(path); e != nil {
		t.Fatal(e)
	}
	target := filepath.Join(dir, "unrelated.json")
	if e := os.WriteFile(target, old, 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(target, path); e != nil {
		t.Skip("symlink unavailable")
	}
	if _, e := readIndex(dir, src); e == nil {
		t.Fatal("followed symlink cache")
	}
	if e := writeIndex(dir, index); e == nil {
		t.Fatal("overwrote symlink cache")
	}
	if actual, _ := os.ReadFile(target); !bytes.Equal(old, actual) {
		t.Fatal("cache touched unrelated target")
	}
}

func TestLibraryIndexUntrustedArt016(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	key := filepath.Join(root, "Fixture.mkv")
	outside := filepath.Join(t.TempDir(), "arbitrary.jpg")
	index := emptyLibraryIndex()
	index.Paths = []string{key}
	index.Items[key] = film{Name: "Fixture", Art: outside}
	if e := writeIndex(dir, index); e != nil {
		t.Fatal(e)
	}
	loaded, e := readIndex(dir, newLibrarySources([]string{root}, nil))
	if e != nil || len(loaded.Paths) != 1 || loaded.Items[key].Art != "" {
		t.Fatal("untrusted artwork path admitted", loaded, e)
	}
}

func largeLibraryFixture016(n int, dir string) (libraryIndex, librarySources) {
	x := emptyLibraryIndex()
	root := filepath.Join(dir, "Movies")
	src := newLibrarySources([]string{root}, nil)
	for i := 0; i < n; i++ {
		p := filepath.Join(root, fmt.Sprintf("Collection-%03d", i/20), fmt.Sprintf("Fictional film %06d.mkv", i))
		x.Paths = append(x.Paths, p)
		x.Items[p] = film{Name: fmt.Sprintf("Fictional film %06d", i), Seconds: float64(3600 + i%1000), Stamp: int64(i)}
		x.Signatures[p] = videoSignature{Media: fileStamp{Size: 1000000 + int64(i), Modified: int64(i), Mode: 0600}}
	}
	return x, src
}
func BenchmarkLibraryIndex016(b *testing.B) {
	for _, n := range []int{10000, 50000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			x, src := largeLibraryFixture016(n, filepath.Join(string(filepath.Separator), "synthetic"))
			data, e := encodeLibraryIndex(x)
			if e != nil {
				b.Fatal(e)
			}
			b.Run("encode", func(b *testing.B) {
				b.ReportAllocs()
				b.ReportMetric(float64(len(data)), "index-bytes")
				for range b.N {
					if _, e := encodeLibraryIndex(x); e != nil {
						b.Fatal(e)
					}
				}
			})
			b.Run("decode", func(b *testing.B) {
				b.ReportAllocs()
				b.ReportMetric(float64(len(data)), "index-bytes")
				for range b.N {
					if got, e := decodeLibraryIndex(data, src, ""); e != nil || len(got.Paths) != n {
						b.Fatal(e, len(got.Paths))
					}
				}
			})
		})
	}
}

func TestLibraryVisibleCache016(t *testing.T) {
	dir := t.TempDir()
	a := newApp(dir)
	x, src := largeLibraryFixture016(50000, dir)
	a.Roots = src.roots
	a.libraryScan.sources = src
	a.publishLibraryIndex(x)
	a.libraryScan.snapshot = x
	a.page = "Library"
	a.query = "Fictional film 000"
	ids := a.visibleLibraryIDs()
	if len(ids) != 1000 {
		t.Fatal(len(ids))
	}
	if allocs := testing.AllocsPerRun(20, func() { _ = a.visibleLibraryIDs() }); allocs != 0 {
		t.Fatal("cached filter allocated", allocs)
	}
	// A changed index revision invalidates the current query.
	k := x.Paths[0]
	next := emptyLibraryIndex()
	next.Paths = []string{k}
	next.Items[k] = film{Name: "Different title"}
	a.publishLibraryIndex(next)
	a.libraryScan.snapshot = next
	if ids := a.visibleLibraryIDs(); len(ids) != 1 {
		t.Fatal("pathname query parity", ids)
	}
	a.query = "Different title"
	if ids := a.visibleLibraryIDs(); !slices.Equal(ids, []string{k}) {
		t.Fatal("new metadata stale", ids)
	}
	a.query = ""
	a.page = "My List"
	a.Saved = []string{k}
	if len(a.visibleLibraryIDs()) != 1 {
		t.Fatal("saved list missing")
	}
	a.Saved[0] = "not-indexed"
	if len(a.visibleLibraryIDs()) != 0 {
		t.Fatal("saved shelf stale")
	}
}

func BenchmarkLibraryVisible016(b *testing.B) {
	x, src := largeLibraryFixture016(50000, filepath.Join(string(filepath.Separator), "synthetic"))
	a := newApp(b.TempDir())
	a.Roots = src.roots
	a.libraryScan.sources = src
	a.publishLibraryIndex(x)
	a.libraryScan.snapshot = x
	a.page = "Library"
	a.query = "fictional film"
	b.Run("query", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			a.libraryView.valid = false
			if len(a.visibleLibraryIDs()) != 50000 {
				b.Fatal("query mismatch")
			}
		}
	})
	b.Run("cached", func(b *testing.B) {
		if len(a.visibleLibraryIDs()) != 50000 {
			b.Fatal("query mismatch")
		}
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			if len(a.visibleLibraryIDs()) != 50000 {
				b.Fatal("cached mismatch")
			}
		}
	})
}
