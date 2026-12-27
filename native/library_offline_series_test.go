package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestNativeOfflineStatusAndDetails(t *testing.T) {
	a := newApp("")
	a.page = "Library"
	k := filepath.Join(t.TempDir(), "cached.mp4")
	a.paths = []string{k}
	a.items[k] = film{Name: "Cached video", Seconds: 60}
	a.libraryScan.setUnavailable([]string{k})
	tt := ui.NewTester(a.view, 1120, 760)
	if !strings.Contains(strings.Join(tt.Texts(), " "), "Unavailable") {
		t.Fatal("unavailable status is not visible")
	}
	if e := tt.Click("Details Cached video"); e != nil {
		t.Fatal(e)
	}
	tt.Advance(500 * time.Millisecond)
	if !strings.Contains(strings.Join(tt.Texts(), " "), "Source unavailable") {
		t.Fatal("detail does not explain unavailable source")
	}
	if _, ok := tt.Find("Refresh"); !ok {
		t.Fatal("refresh unavailable in details")
	}
}

func TestSeriesQueueFromResumeAndEpisodeOrder(t *testing.T) {
	matrixEnabled(t, "MEDIA")
	d := t.TempDir()
	src := matrixFixture(t, d, matrixCases[0], "320x180", 12)
	a := newApp(d)
	defer a.stop()
	a.page = "Library"
	a.series = "Echo"
	names := []string{
		filepath.Join(d, "Collection A", "Echo", "Season 1", "Echo.S01E01.mp4"),
		filepath.Join(d, "Collection A", "Echo", "Season 1", "Echo.S01E02.mp4"),
		filepath.Join(d, "Collection A", "Echo", "Season 2", "Echo.S02E01.mp4"),
		filepath.Join(d, "Collection B", "Echo", "Season 1", "Echo.S01E01.mp4"),
	}
	for _, k := range names {
		if e := os.MkdirAll(filepath.Dir(k), 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.Link(src, k); e != nil {
			b, e := os.ReadFile(src)
			if e != nil {
				t.Fatal(e)
			}
			if e = os.WriteFile(k, b, 0600); e != nil {
				t.Fatal(e)
			}
		}
		a.items[k] = identify(k)
	}
	// Input order intentionally inconsistent with episode order.
	a.paths = []string{names[2], names[3], names[1], names[0]}
	a.seriesKey = seriesIdentity(names[0], "Echo")
	a.Recent = []string{names[3], names[1]}
	a.Pos[names[3]] = 5
	a.Pos[names[1]] = 2.5
	rows := a.visibleLibraryIDs()
	if !reflect.DeepEqual(rows, names[:3]) {
		t.Fatalf("wrong episode sequence %v", rows)
	}
	if !a.startSeriesQueue("", true) || a.now != names[1] || !reflect.DeepEqual(a.queue, []string{names[2]}) {
		t.Fatal("continue series selected wrong identity or queue")
	}
	tt := ui.NewTester(a.view, 800, 560)
	matrixWait(t, a, tt, 8*time.Second, "actual resumed episode frame", func() bool { return a.loaded && a.p.Position() > 2*time.Second && matrixMarker(tt) == 1 })
	if !a.advanceQueue() || a.now != names[2] || len(a.queue) != 0 {
		t.Fatal("ordered next episode failed")
	}
	a.stop()
	if !a.startSeriesQueue(names[0], false) || !reflect.DeepEqual(a.queue, names[1:3]) {
		t.Fatal("play from episode did not retain full ordered series")
	}
}

func TestNativeSeriesCardsShowEpisodeCountsAndFolderIdentity(t *testing.T) {
	a := newApp("")
	a.page = "Library"
	d := t.TempDir()
	paths := []string{
		filepath.Join(d, "A", "Echo", "Season 1", "Echo.S01E01.mp4"),
		filepath.Join(d, "A", "Echo", "Season 2", "Echo.S02E01.mp4"),
		filepath.Join(d, "B", "Echo", "Season 1", "Echo.S01E01.mp4"),
	}
	for _, k := range paths {
		a.items[k] = identify(k)
	}
	a.paths = paths
	tt := ui.NewTester(a.view, 1120, 760)
	texts := strings.Join(tt.Texts(), " ")
	if !strings.Contains(texts, "2 episodes  A/Echo") || !strings.Contains(texts, "1 episode  B/Echo") {
		t.Fatalf("missing distinct series identity/card counts: %s", texts)
	}
}
