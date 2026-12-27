package main

import (
	"github.com/egoist/mygo/ui"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestOpenPathsSelection(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "collection")
	if e := os.Mkdir(folder, 0700); e != nil {
		t.Fatal(e)
	}
	files := []string{filepath.Join(dir, "movie.M2TS"), filepath.Join(dir, "old.WMV"), filepath.Join(dir, "note.txt")}
	for _, p := range files {
		if e := os.WriteFile(p, []byte("fixture"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	a := newApp("")
	v, changed := a.collectOpenPaths([]string{folder, files[0], files[1], files[0], files[2], filepath.Join(dir, "missing.mp4")})
	if !changed || !reflect.DeepEqual(v, files[:2]) || !reflect.DeepEqual(a.Files, files[:2]) || !reflect.DeepEqual(a.Roots, []string{folder}) {
		t.Fatalf("unexpected startup collection %v %v %v", v, a.Files, a.Roots)
	}
	v, changed = a.collectOpenPaths([]string{files[0]})
	if changed || len(v) != 1 {
		t.Fatal("reopening known video should play without adding twice")
	}
}
func TestOpenPathBatchActualPlayback(t *testing.T) {
	matrixEnabled(t, "MEDIA")
	d := t.TempDir()
	video := matrixFixture(t, d, matrixCases[0], "320x180", 10)
	second := filepath.Join(d, "next.mp4")
	b, e := os.ReadFile(video)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(second, b, 0600); e != nil {
		t.Fatal(e)
	}
	a := newApp(d)
	defer a.stop()
	paths, _ := a.collectOpenPaths([]string{video, second})
	if !a.openPathBatch(paths) || a.now != video || len(a.queue) != 1 || a.queue[0] != second || a.items[video].Name == "" {
		t.Fatal("native file batch not opened")
	}
	// A scan may publish an empty inventory before its first file probe.
	a.publishLibraryIndex(emptyLibraryIndex())
	if a.items[video].Name == "" || len(a.paths) != 0 {
		t.Fatal("active title lost or invented indexed path")
	}
	tt := ui.NewTester(a.view, 800, 560)
	matrixWait(t, a, tt, 8*time.Second, "actual opened file marker", func() bool { return a.loaded && matrixMarker(tt) == 0 })
	if !a.advanceQueue() || a.now != second || len(a.queue) != 0 || a.items[second].Name == "" {
		t.Fatal("second opened file unavailable")
	}
}
