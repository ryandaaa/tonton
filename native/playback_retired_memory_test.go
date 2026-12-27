//go:build linux && (amd64 || arm64)

package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestAdvancedRetiredFramePoolReleased(t *testing.T) {
	advancedTest(t)
	dir := t.TempDir()
	path := matrixFixture(t, dir, matrixCases[0], "640x360", 12)
	a := newApp(dir)
	defer a.stop()
	// Keep retired players deliberately reachable. Teardown must release
	// their owned frame buffers rather than relying only on eventual GC.
	var retired []*mpvPlayer
	for i := 0; i < 6; i++ {
		a.Pos[path] = 0
		if !a.openVideo(path, path) {
			t.Fatal(a.notice)
		}
		tt := ui.NewTester(a.view, 1120, 720)
		p, ok := a.p.(*mpvPlayer)
		if !ok {
			t.Fatal("Advanced missing")
		}
		matrixWait(t, a, tt, 8*time.Second, "actual consumed frame", func() bool {
			return a.loaded && p.Ready() && p.Diagnostics().UIConsumed > 0 && matrixMarker(tt) == 0
		})
		a.stop()
		select {
		case <-p.ClosedDone():
		case <-time.After(5 * time.Second):
			t.Fatal("retired player did not close")
		}
		retired = append(retired, p)
		for _, old := range retired {
			old.frameMu.Lock()
			remaining := old.latest != nil || old.displayed != nil || len(old.freeFrames) != 0 || old.freeFrameBytes != 0
			old.frameMu.Unlock()
			if remaining || old.bitmap != nil {
				t.Fatal("retired player still owns a video frame or bitmap")
			}
		}
	}
}
