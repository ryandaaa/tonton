//go:build linux && (amd64 || arm64)

package main

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Opt-in wall-clock stress. The synthetic file's visible patch changes every
// two seconds. Checks actual frames, not requested properties. Null audio and
// software/headless output cannot certify physical audio or graphics devices.
func TestAdvancedLongSoak(t *testing.T) {
	if os.Getenv("TONTON_SOAK_MINUTES") == "" {
		t.Skip("set TONTON_SOAK_MINUTES=1..120 and MPV_TEST=1")
	}
	minutes, err := strconv.Atoi(os.Getenv("TONTON_SOAK_MINUTES"))
	if err != nil || minutes < 1 || minutes > 120 {
		t.Fatal("TONTON_SOAK_MINUTES must be in 1..120")
	}
	advancedTest(t)
	d := t.TempDir()
	path := matrixFixture(t, d, matrixCases[5], "640x360", 30)
	original, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	begin := time.Now()
	deadline := begin.Add(time.Duration(minutes) * time.Minute)
	logEvery := begin
	var seeks, restarts, liveSwitches int
	var peak int64
	var highestDrops int64
	var a *app
	var tt *ui.Tester
	open := func() {
		// Fresh real backend; no persisted resume can mask first marker.
		dir := filepath.Join(d, "state")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		a = newApp(dir)
		a.Pos[path] = 0
		a.items[path] = identify(path)
		a.play(path)
		if a.p == nil {
			t.Fatal(a.notice)
		}
		tt = ui.NewTester(a.view, 800, 560)
		matrixWait(t, a, tt, 12*time.Second, "initial decoded frame", func() bool { return a.loaded && a.p.Ready() && matrixMarker(tt) >= 0 })
	}
	closePlayer := func() {
		if a == nil || a.p == nil {
			return
		}
		p := a.p.(*mpvPlayer)
		a.stop()
		select {
		case <-p.done:
		case <-time.After(5 * time.Second):
			t.Fatal("native decoder did not finish teardown")
		}
	}
	defer closePlayer()
	open()
	for time.Now().Before(deadline) {
		p := a.p.(*mpvPlayer)
		target := time.Duration((10+seeks*8)%24)*time.Second + 500*time.Millisecond
		// Ensure the immediately following decoded frame really comes from
		// the requested timeline; the seek must update both clock and pixels.
		matrixSeek(t, a, tt, target)
		seeks++
		if seeks%3 == 0 {
			for _, tr := range p.Tracks() {
				if tr.Kind == "audio" && !tr.Selected {
					if !p.Playing() {
						p.Play()
					}
					if !p.SelectTrack("audio", tr.ID) {
						t.Fatal("track request rejected")
					}
					matrixWait(t, a, tt, 5*time.Second, "live audio switch", func() bool { return selectedAdvanced(p, "audio", tr.ID, false) })
					liveSwitches++
					break
				}
			}
		}
		p.Play()
		// Observe steady actual native UI playback for 7 seconds per cycle,
		// checking the decoder reports forward progress. This is wall time.
		steady := time.Now().Add(7 * time.Second)
		startPos := p.Position()
		var pictures int
		for time.Now().Before(steady) && time.Now().Before(deadline) {
			// Wall-clock soak samples actual frames four times per second.
			// High-rate redraw throughput is measured separately.
			tt.Advance(250 * time.Millisecond)
			if a.p == nil || p.Err() != nil {
				t.Fatalf("steady playback failed: %v / %s", p.Err(), a.notice)
			}
			if matrixMarker(tt) >= 0 {
				pictures++
			}
			time.Sleep(200 * time.Millisecond)
		}
		if time.Now().Before(deadline) && (pictures == 0 || p.Position() < startPos+4*time.Second) {
			t.Fatalf("steady playback stalled at %v from %v, marker samples %d", p.Position(), startPos, pictures)
		}
		diag := p.Diagnostics()
		highestDrops = max(highestDrops, diag.DecodedDrops+diag.OutputDrops)
		peak = max(peak, matrixRSS())
		if seeks%10 == 0 && time.Now().Before(deadline) {
			closePlayer()
			restarts++
			open()
		}
		if time.Now().After(logEvery) {
			t.Logf("SOAK elapsed=%v seeks=%d restarts=%d live_switches=%d peak_RSS=%.1fMiB decoder+output_max=%d renderer=%s", time.Since(begin).Round(time.Second), seeks, restarts, liveSwitches, float64(peak)/1048576, highestDrops, diag.Renderer)
			logEvery = time.Now().Add(time.Minute)
		}
	}
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(original, after) || original.Size() != after.Size() || !original.ModTime().Equal(after.ModTime()) {
		t.Fatal("fixture changed")
	}
	t.Logf("SOAK COMPLETE wall=%v seeks=%d reopen=%d live_switches=%d peak_RSS=%.1fMiB decoder+output_max=%d", time.Since(begin), seeks, restarts, liveSwitches, float64(peak)/1048576, highestDrops)
	if seeks == 0 {
		t.Fatal("no actual seek exercised")
	}
}
