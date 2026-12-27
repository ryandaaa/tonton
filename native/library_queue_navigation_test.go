package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestNativeOrderedQueueBothDirections(t *testing.T) {
	matrixEnabled(t, "MEDIA")
	d := t.TempDir()
	source := matrixFixture(t, d, matrixCases[0], "320x180", 12)
	a := newApp(d)
	defer a.stop()
	a.page = "Library"
	var ids []string
	for _, name := range []string{"One.mp4", "Two.mp4", "Three.mp4", "Other.mp4"} {
		k := filepath.Join(d, name)
		if e := os.Link(source, k); e != nil {
			t.Fatal(e)
		}
		a.items[k] = identify(k)
		ids = append(ids, k)
	}
	if !a.startOrderedQueue(ids[:3], ids[1]) || !reflect.DeepEqual(a.queueBack, ids[:1]) || !reflect.DeepEqual(a.queue, ids[2:3]) {
		t.Fatal("start from middle did not retain both directions")
	}
	tt := ui.NewTester(a.view, 800, 560)
	matrixWait(t, a, tt, 8*time.Second, "second video ready", func() bool { return a.loaded && a.now == ids[1] && a.p.Ready() })
	a.p.Pause()
	matrixWait(t, a, tt, 5*time.Second, "paused before previous", func() bool { return !a.p.Playing() })
	tt.Key(0, ui.KeyP)
	matrixWait(t, a, tt, 8*time.Second, "actual previous video remains paused", func() bool {
		return a.now == ids[0] && a.loaded && !a.p.Playing() && matrixMarker(tt) == 0
	})
	if len(a.queueBack) != 0 || !reflect.DeepEqual(a.queue, ids[1:3]) {
		t.Fatal("previous disturbed queue order")
	}
	tt.Key(0, ui.KeyN)
	matrixWait(t, a, tt, 8*time.Second, "actual next video remains paused", func() bool {
		return a.now == ids[1] && a.loaded && !a.p.Playing() && matrixMarker(tt) == 0
	})
	if !reflect.DeepEqual(a.queueBack, ids[:1]) || !reflect.DeepEqual(a.queue, ids[2:3]) {
		t.Fatal("next disturbed reverse queue")
	}
	tt.Key(0, ui.KeyN)
	matrixWait(t, a, tt, 8*time.Second, "final queued video remains paused", func() bool {
		return a.now == ids[2] && a.loaded && !a.p.Playing() && matrixMarker(tt) == 0
	})
	if len(a.queue) != 0 || !reflect.DeepEqual(a.queueBack, ids[:2]) {
		t.Fatal("last video lost previous entries")
	}
	a.queue = []string{filepath.Join(d, "missing.mp4")}
	current := a.p
	if a.navigateQueue(true, true) || a.p != current || len(a.queue) != 1 || !reflect.DeepEqual(a.queueBack, ids[:2]) {
		t.Fatal("failed candidate consumed queue or replaced current player")
	}
	a.play(ids[3])
	if a.now != ids[3] || len(a.queue) != 0 || len(a.queueBack) != 0 {
		t.Fatal("single video inherited unrelated queue")
	}
}

func TestContextualPlaylistQueueUsesVisibleMembership(t *testing.T) {
	a := newApp("")
	a.page = "Playlists"
	a.collection = "Example"
	a.Lists["Example"] = []string{"one.mp4", "two.mp4"}
	for _, k := range []string{"one.mp4", "two.mp4", "other.mp4"} {
		a.items[k] = identify(k)
	}
	if !reflect.DeepEqual(a.contextualQueue("two.mp4"), []string{"one.mp4", "two.mp4"}) ||
		a.contextualQueue("other.mp4") != nil {
		t.Fatal("playlist membership not respected")
	}
	a.query = "one"
	if a.contextualQueue("one.mp4") != nil {
		t.Fatal("a search result unexpectedly inherited playlist order")
	}
}
