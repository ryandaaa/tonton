//go:build linux && (amd64 || arm64)

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func chapterFixture(t *testing.T, d string) string {
	t.Helper()
	original := matrixFixture(t, d, matrixCases[0], "320x180", 14)
	meta := filepath.Join(d, "chapters.txt")
	err := os.WriteFile(meta, []byte(";FFMETADATA1\n[CHAPTER]\nTIMEBASE=1/1000\nSTART=0\nEND=4000\ntitle=Opening\n[CHAPTER]\nTIMEBASE=1/1000\nSTART=4000\nEND=8000\ntitle=Middle\n[CHAPTER]\nTIMEBASE=1/1000\nSTART=8000\nEND=14000\ntitle=Closing\n"), 0600)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(d, "chapters.mkv")
	if b, e := exec.Command("ffmpeg", "-nostdin", "-loglevel", "error", "-i", original, "-i", meta, "-map", "0", "-map_metadata", "1", "-map_chapters", "1", "-c", "copy", path).CombinedOutput(); e != nil {
		t.Fatalf("chapter fixture %v: %s", e, b)
	}
	return path
}
func TestAdvancedChaptersAndFrameStep(t *testing.T) {
	advancedTest(t)
	d := t.TempDir()
	a, tt, _ := matrixOpen(t, d, chapterFixture(t, d))
	p := a.transport()
	if p == nil {
		t.Fatal("transport unavailable")
	}
	waitAdvanced(t, a, tt, "read actual chapters", func() bool { return len(p.Chapters()) == 3 })
	if p.Chapters()[1].Title != "Middle" || p.Chapters()[2].At != 8*time.Second {
		t.Fatalf("wrong chapters: %+v", p.Chapters())
	}
	a.p.Pause()
	if p.SelectChapter(90) || !p.SelectChapter(1) {
		t.Fatal("chapter validation failed")
	}
	waitAdvanced(t, a, tt, "middle chapter marker", func() bool {
		return a.p.Position() > 3900*time.Millisecond && a.p.Position() < 4200*time.Millisecond && matrixMarker(tt) == 2
	})
	tt.Key(0, ui.KeyPageDown)
	waitAdvanced(t, a, tt, "next chapter keyboard", func() bool {
		return a.p.Position() > 7900*time.Millisecond && a.p.Position() < 8200*time.Millisecond && matrixMarker(tt) == 1
	})
	matrixSeek(t, a, tt, 1958*time.Millisecond)
	before := a.p.Position()
	tt.Key(0, ui.KeyPeriod)
	waitAdvanced(t, a, tt, "next actual frame", func() bool { return a.p.Position() > before && matrixMarker(tt) == 1 && !a.p.Playing() })
	tt.Key(0, ui.KeyComma)
	waitAdvanced(t, a, tt, "previous actual frame", func() bool { return a.p.Position() < 2*time.Second && matrixMarker(tt) == 0 && !a.p.Playing() })
}
func TestAdvancedLoopRange(t *testing.T) {
	advancedTest(t)
	d := t.TempDir()
	a, tt, _ := matrixOpen(t, d, matrixFixture(t, d, matrixCases[0], "320x180", 14))
	p := a.transport()
	if p == nil {
		t.Fatal("transport unavailable")
	}
	matrixSeek(t, a, tt, 2500*time.Millisecond)
	a.setLoopStart()
	waitAdvanced(t, a, tt, "read loop A", func() bool { return p.LoopRange().HasStart && p.LoopRange().Start > 2400*time.Millisecond })
	if p.MarkLoopEnd(2600 * time.Millisecond) {
		t.Fatal("invalid too-short loop accepted")
	}
	matrixSeek(t, a, tt, 5500*time.Millisecond)
	a.setLoopEnd()
	waitAdvanced(t, a, tt, "read loop B", func() bool { return p.LoopRange().HasEnd && p.LoopRange().End > 5400*time.Millisecond })
	a.p.Play()
	// The decoder must actually loop from blue into the green A marker.
	matrixWait(t, a, tt, 5*time.Second, "loop B to A", func() bool {
		return a.p.Position() < 3400*time.Millisecond && a.p.Position() > 2300*time.Millisecond && matrixMarker(tt) == 1
	})
	matrixWait(t, a, tt, 6*time.Second, "first pass reaches blue", func() bool { return a.p.Position() > 4400*time.Millisecond && matrixMarker(tt) == 2 })
	matrixWait(t, a, tt, 5*time.Second, "second loop B to A", func() bool {
		return a.p.Position() < 3400*time.Millisecond && a.p.Position() > 2300*time.Millisecond && matrixMarker(tt) == 1
	})
	if !p.ClearLoopRange() {
		t.Fatal("clear rejected")
	}
	waitAdvanced(t, a, tt, "loop cleared", func() bool { return !p.LoopRange().HasStart && !p.LoopRange().HasEnd })
	matrixWait(t, a, tt, 6*time.Second, "passes previous B after clear", func() bool { return a.p.Position() > 5700*time.Millisecond })
}

func TestAdvancedTransportMenus(t *testing.T) {
	advancedTest(t)
	d := t.TempDir()
	a, tt, _ := matrixOpen(t, d, chapterFixture(t, d))
	p := a.transport()
	a.p.Pause()
	waitAdvanced(t, a, tt, "read actual chapter list", func() bool { return len(p.Chapters()) == 3 })
	click := func(label string) {
		t.Helper()
		if e := tt.Click(label); e != nil {
			t.Fatalf("click %s: %v; %v", label, e, tt.Texts())
		}
	}
	click("1×")
	if a.menu != "Playback tools" {
		t.Fatal("speed button did not open tools")
	}
	if dir := os.Getenv("TONTON_ENGINE_SCREEN"); dir != "" {
		renderAdvancedScreenshot(t, tt, filepath.Join(dir, "tonton-playback-tools.png"))
	}
	click("Chapters")
	if dir := os.Getenv("TONTON_ENGINE_SCREEN"); dir != "" {
		renderAdvancedScreenshot(t, tt, filepath.Join(dir, "tonton-chapters.png"))
	}
	click("0:04  Middle")
	waitAdvanced(t, a, tt, "chapter menu actual frame", func() bool {
		return a.p.Position() > 3900*time.Millisecond && a.p.Position() < 4200*time.Millisecond && matrixMarker(tt) == 2
	})
	click("1×")
	click("Speed 1×")
	click("1.5×")
	if a.Rate != 1.5 {
		t.Fatal("speed was not applied")
	}
	waitAdvanced(t, a, tt, "closed speed menu", func() bool { return !a.opened })
}

func TestAdvancedMuteShortcutRestoresVolume(t *testing.T) {
	advancedTest(t)
	d := t.TempDir()
	a, tt, _ := matrixOpen(t, d, matrixFixture(t, d, matrixCases[0], "320x180", 12))
	a.setPlayerVolume(.35)
	tt.Key(0, ui.KeyM)
	if a.Volume != 0 || a.lastAudibleVolume != .35 {
		t.Fatal("mute failed")
	}
	tt.Key(0, ui.KeyM)
	if a.Volume != .35 {
		t.Fatal("unmute did not restore volume")
	}
	tt.Key(0, ui.KeyM)
	if a.Volume != 0 {
		t.Fatal("second mute failed")
	}
	tt.Key(0, ui.KeyUp)
	if a.Volume < .049 || a.Volume > .051 {
		t.Fatalf("volume up from muted: %f", a.Volume)
	}
}
