package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestWatchedProgressNativeAndPersistence(t *testing.T) {
	dir := t.TempDir()
	a := newApp(dir)
	a.page = "Library"
	key := filepath.Join(dir, "Sample.mp4")
	a.paths = []string{key}
	a.items[key] = film{Name: "Sample", Seconds: 60}
	a.recordPlaybackProgress(key, 15, false)
	a.popup("Actions", key, 350, 220)
	tt := ui.NewTester(a.view, 1120, 760)
	if err := tt.Click("Mark as watched"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(250 * time.Millisecond)
	if !a.Watched[key] || a.Pos[key] != 0 || !strings.Contains(strings.Join(tt.Texts(), " "), "Watched") {
		t.Fatal("mark watched did not update the card and clear resume")
	}
	a.recordPlaybackProgress(key, .2, false)
	if !a.Watched[key] || a.Pos[key] != 0 {
		t.Fatal("brief reopen erased completion")
	}
	if restored := newApp(dir); !restored.Watched[key] || restored.Pos[key] != 0 {
		t.Fatal("completion did not persist")
	}
	a.popup("Actions", key, 350, 220)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("Mark as unwatched"); err != nil {
		t.Fatalf("%v; texts=%v", err, tt.Texts())
	}
	tt.Advance(250 * time.Millisecond)
	if a.Watched[key] || newApp(dir).Watched[key] {
		t.Fatal("unwatched state did not persist")
	}
	a.recordPlaybackProgress(key, 60, true)
	a.recordPlaybackProgress(key, 3, false)
	if a.Watched[key] || a.Pos[key] != 3 {
		t.Fatal("real rewatch should have a new resume")
	}
}

func TestSeriesContinueAfterActualEOF(t *testing.T) {
	matrixEnabled(t, "MEDIA")
	d := t.TempDir()
	fixtureDir := filepath.Join(d, "fixtures")
	showDir := filepath.Join(d, "Ongoing", "Season 1")
	if err := os.MkdirAll(fixtureDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(showDir, 0700); err != nil {
		t.Fatal(err)
	}
	fixture1 := matrixFixture(t, fixtureDir, matrixCases[0], "320x180", 3)
	first := filepath.Join(showDir, "Ongoing.S01E01.mp4")
	if err := os.Rename(fixture1, first); err != nil {
		t.Fatal(err)
	}
	fixture2 := matrixFixture(t, fixtureDir, matrixCases[0], "320x180", 12)
	second := filepath.Join(showDir, "Ongoing.S01E02.mp4")
	if err := os.Rename(fixture2, second); err != nil {
		t.Fatal(err)
	}
	a := newApp(d)
	defer a.stop()
	a.page = "Library"
	a.series = "Ongoing"
	a.seriesKey = seriesIdentity(first, "Ongoing")
	a.paths = []string{second, first}
	a.items[first] = identify(first)
	a.items[second] = identify(second)
	if !a.startSeriesQueue("", true) || a.now != first {
		t.Fatal("initial series did not start first episode")
	}
	tt := ui.NewTester(a.view, 800, 560)
	matrixWait(t, a, tt, 15*time.Second, "actual EOF then first frame of second episode", func() bool {
		return a.now == second && a.loaded && matrixMarker(tt) == 0
	})
	if !a.Watched[first] || a.Watched[second] || a.Pos[first] != 0 {
		t.Fatalf("EOF completion wrong: watched=%v pos=%v", a.Watched, a.Pos)
	}
	a.stop()
	restored := newApp(d)
	restored.page, restored.series, restored.seriesKey = a.page, a.series, a.seriesKey
	restored.paths, restored.items = a.paths, a.items
	if !restored.Watched[first] || restored.Watched[second] || restored.seriesContinue(restored.visibleLibraryIDs()) != second {
		t.Fatal("series did not remember next unwatched episode after restart")
	}
	restored.Pos[second] = 0
	if restored.seriesContinue(restored.visibleLibraryIDs()) != second {
		t.Fatal("completed episode did not lead to next episode with no partial resume")
	}
}

// Immersive playback must keep the cursor usable for controls and menus,
// while a stationary pointer over the film disappears in fullscreen.
func TestFullscreenCursorAndControls(t *testing.T) {
	matrixEnabled(t, "MEDIA")
	d := t.TempDir()
	a, tt, _ := matrixOpen(t, d, matrixFixture(t, d, matrixCases[0], "320x180", 20))
	a.full = true
	tt.Move(400, 280)
	a.motion = tt.Now().Add(-4 * time.Second)
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	if tt.Cursor() != ui.CursorNone {
		t.Fatalf("idle fullscreen cursor visible: %v", tt.Cursor())
	}
	tt.Move(410, 285)
	tt.Advance(500 * time.Millisecond)
	if tt.Cursor() == ui.CursorNone {
		t.Fatal("moving pointer did not reveal cursor")
	}
	a.motion = tt.Now().Add(-4 * time.Second)
	tt.Move(400, 530)
	a.motion = tt.Now().Add(-4 * time.Second)
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	if tt.Cursor() == ui.CursorNone {
		t.Fatal("pointer over transport was hidden")
	}
	tt.Move(400, 280)
	a.motion = tt.Now().Add(-4 * time.Second)
	a.popup("Audio & subtitles", "", 350, 220)
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	if tt.Cursor() == ui.CursorNone {
		t.Fatal("cursor disappeared with a menu open")
	}
	a.opened = false
	a.full = false
	a.motion = tt.Now().Add(-4 * time.Second)
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	if tt.Cursor() == ui.CursorNone {
		t.Fatal("cursor disappeared in windowed playback")
	}
}
