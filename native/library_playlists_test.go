package main

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestPlaylistManagementNative(t *testing.T) {
	a := newApp(t.TempDir())
	a.page = "Playlists"
	if !a.createPlaylist("Weekend", "first.mp4") || !a.createPlaylist("Later", "third.mp4") {
		t.Fatal(a.notice)
	}
	a.Lists["Weekend"] = append(a.Lists["Weekend"], "second.mp4")
	a.collection = "Weekend"
	a.offset = 30
	if a.createPlaylist("weekend", "") || a.renamePlaylist("Weekend", "Later") {
		t.Fatal("duplicate accepted")
	}
	a.notice = ""
	tt := ui.NewTester(a.view, 1120, 760)
	click := func(label string) {
		t.Helper()
		if e := tt.Click(label); e != nil {
			t.Fatalf("click %s: %v %v", label, e, tt.Texts())
		}
		tt.Advance(500 * time.Millisecond)
	}
	click("More")
	click("Rename playlist")
	// Set draft directly to model a user entering the text, then click
	// the actual native Save button; data survives a real store reload.
	a.draft = "Friday"
	click("Save")
	if a.collection != "Friday" || !reflect.DeepEqual(a.Lists["Friday"], []string{"first.mp4", "second.mp4"}) {
		t.Fatalf("rename lost ordered entries %+v", a.Lists)
	}
	if _, exists := a.Lists["Weekend"]; exists {
		t.Fatal("old playlist remains")
	}
	a.movePlaylistItem("second.mp4", -1)
	if a.Lists["Friday"][0] != "second.mp4" {
		t.Fatal("move not applied")
	}
	a.save()
	b := newApp(a.dir)
	if !reflect.DeepEqual(b.Lists["Friday"], a.Lists["Friday"]) {
		t.Fatal("persisted order changed")
	}
	click("More")
	click("Delete playlist")
	click("Cancel")
	if a.Lists["Friday"] == nil {
		t.Fatal("cancel deleted playlist")
	}
	click("More")
	click("Delete playlist")
	click("Delete")
	if _, ok := a.Lists["Friday"]; ok || a.collection != "Later" {
		t.Fatal("delete did not select remaining playlist")
	}
	if !reflect.DeepEqual(a.Lists["Later"], []string{"third.mp4"}) {
		t.Fatal("other playlist changed")
	}
}
func TestPlaylistQueueFullPaging(t *testing.T) {
	matrixEnabled(t, "MEDIA")
	d := t.TempDir()
	original := matrixFixture(t, d, matrixCases[0], "320x180", 14)
	a := newApp(d)
	defer a.stop()
	a.page = "Playlists"
	a.createPlaylist("Long list", "")
	var all []string
	for i := 0; i < 35; i++ {
		k := filepath.Join(d, fmt.Sprintf("clip-%02d.mp4", i))
		if e := os.Link(original, k); e != nil {
			b, e := os.ReadFile(original)
			if e != nil {
				t.Fatal(e)
			}
			if e = os.WriteFile(k, b, 0600); e != nil {
				t.Fatal(e)
			}
		}
		a.items[k] = film{Name: fmt.Sprintf("Clip %02d", i), Seconds: 14}
		all = append(all, k)
	}
	a.Lists[a.collection] = all
	a.offset = 30
	tt := ui.NewTester(a.view, 1120, 760)
	// Clicking the actual button on page 2 starts all 35 entries, not
	// the 5 visible ones or the second page's first entry.
	if e := tt.Click("Play all"); e != nil {
		t.Fatalf("native play all %v", e)
	}
	if a.p == nil || a.now != all[0] || !reflect.DeepEqual(a.queue, all[1:]) {
		t.Fatalf("truncated queue %d now %s notice %s", len(a.queue), a.now, a.notice)
	}
	if !a.advanceQueue() || a.now != all[1] || len(a.queue) != 33 {
		t.Fatal("next item did not preserve full queue")
	}
	a.stop()
	a.queue = nil
	if !a.startPlaylist(all[32]) || a.now != all[32] || !reflect.DeepEqual(a.queue, all[33:]) {
		t.Fatal("play from here failed")
	}
	a.stop()
	a.queue = nil
	a.Pos[all[0]] = 5.0
	if !a.playFromStart(all[0]) || a.Pos[all[0]] != 0 {
		t.Fatal("restart did not reset resume")
	}
	tt = ui.NewTester(a.view, 800, 560)
	matrixWait(t, a, tt, 8*time.Second, "restart rendered first marker", func() bool { return a.loaded && a.p.Position() < 2*time.Second && matrixMarker(tt) == 0 })
	if a.playFromStart(filepath.Join(d, "missing.mp4")) {
		t.Fatal("missing file accepted")
	}
}
