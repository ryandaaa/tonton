package main

import (
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSeriesFolderIdentity(t *testing.T) {
	a := newApp("")
	a.page = "Library"
	base := t.TempDir()
	a1 := filepath.Join(base, "Collection A", "Echo", "Season 1", "Echo.S01E01.mp4")
	a2 := filepath.Join(base, "Collection A", "Echo", "Season 2", "Echo.S02E01.mp4")
	b1 := filepath.Join(base, "Collection B", "Echo", "Season 1", "Echo.S01E01.mp4")
	a.paths = []string{a2, b1, a1}
	for _, k := range a.paths {
		a.items[k] = identify(k)
	}
	ids := a.visibleLibraryIDs()
	if len(ids) != 2 {
		t.Fatalf("collapsed unrelated series or split seasons: %v", ids)
	}
	a.detail(a2)
	if a.series != "Echo" || a.seriesKey == "" {
		t.Fatal("series identity not selected")
	}
	ids = a.visibleLibraryIDs()
	if !reflect.DeepEqual(ids, []string{a1, a2}) {
		t.Fatalf("wrong series episodes: %v", ids)
	}
}
func TestLibraryFullSortSearchAndNativeMenu(t *testing.T) {
	a := newApp("")
	a.page = "Library"
	for i := 34; i >= 0; i-- {
		k := fmt.Sprintf("/library/video-%02d.mp4", i)
		f := film{Name: fmt.Sprintf("Video %02d", i), Seconds: float64(i+1) * 60, Stamp: int64(34 - i)}
		if i == 3 {
			f.Seconds = 0
		}
		a.paths = append(a.paths, k)
		a.items[k] = f
	}
	a.offset = 30
	tt := ui.NewTester(a.view, 1120, 760)
	if e := tt.Click("Sort"); e != nil {
		t.Fatal(e)
	}
	tt.Advance(500 * time.Millisecond)
	if e := tt.Click("Title A–Z"); e != nil {
		t.Fatalf("sort menu: %v %v", e, tt.Texts())
	}
	tt.Advance(500 * time.Millisecond)
	rows := a.visibleLibraryIDs()
	if a.offset != 0 || filepath.Base(rows[0]) != "video-00.mp4" || filepath.Base(rows[34]) != "video-34.mp4" {
		t.Fatalf("wrong full sorted page %d %v", a.offset, rows)
	}
	a.librarySort = "Shortest"
	rows = a.visibleLibraryIDs()
	if filepath.Base(rows[0]) != "video-00.mp4" || filepath.Base(rows[34]) != "video-03.mp4" {
		t.Fatal("unknown duration not last")
	}
	a.query = "Video 00"
	if rows = a.visibleLibraryIDs(); len(rows) != 1 || filepath.Base(rows[0]) != "video-00.mp4" {
		t.Fatalf("exact phrase search: %v", rows)
	}
	a.query = "34 video"
	if rows = a.visibleLibraryIDs(); len(rows) != 1 || filepath.Base(rows[0]) != "video-34.mp4" {
		t.Fatalf("fallback token search: %v", rows)
	}
}

func TestEpisodeDisplayName(t *testing.T) {
	for _, tc := range []struct{ path, code, want string }{
		{"Night.Transit.S01E03.mp4", "S01E03", "Episode 3"},
		{"Night.Transit.S01E04.The_Last_Train.1080p.WEB-DL.mkv", "S01E04", "Episode 4  The Last Train"},
		{"Night.Transit.S01E05.1080p.mkv", "S01E05", "Episode 5"},
		{"Night.Transit.S02E12.mkv", "S02E12", "Episode 12"},
	} {
		if got := episodeDisplayName(tc.path, tc.code); got != tc.want {
			t.Fatalf("%s: got %q want %q", tc.path, got, tc.want)
		}
	}
}
