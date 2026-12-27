//go:build linux && (amd64 || arm64)

package main

import (
	"crypto/sha256"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestAdvancedCaptureActualDisplayedFrame(t *testing.T) {
	advancedTest(t)
	d := t.TempDir()
	source := matrixFixture(t, d, matrixCases[0], "640x360", 12)
	before, e := os.ReadFile(source)
	if e != nil {
		t.Fatal(e)
	}
	hash := sha256.Sum256(before)
	a, tt, _ := matrixOpen(t, d, source)
	a.p.Pause()
	tt.Frame()
	if err := tt.Click("1×"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if _, ok := tt.Find("Save frame"); !ok {
		t.Fatal("Save frame absent from native playback tools")
	}
	tt.Key(0, ui.KeyEscape)
	matrixSeek(t, a, tt, 5250*time.Millisecond)
	p, ok := a.p.(displayedFrameCapturer)
	if !ok {
		t.Fatal("frame capture missing")
	}
	frame := p.CaptureDisplayedFrame()
	if !validCapturedFrame(frame) {
		t.Fatal("no actual decoded frame")
	}
	// Seek away; capture bytes must remain independent of the frame pool.
	matrixSeek(t, a, tt, 500*time.Millisecond)
	path := filepath.Join(d, "captured.png")
	if e := writeCapturedFrame(path, frame); e != nil {
		t.Fatal(e)
	}
	f, e := os.Open(path)
	if e != nil {
		t.Fatal(e)
	}
	img, e := png.Decode(f)
	f.Close()
	if e != nil {
		t.Fatal(e)
	}
	b := img.Bounds()
	r, g, blue, _ := img.At(b.Dx()/2, b.Dy()/2).RGBA()
	if blue < 100*257 || blue < 2*r || blue < 2*g {
		t.Fatal("captured PNG is not the actual earlier blue marker", r, g, blue)
	}
	after, e := os.ReadFile(source)
	if e != nil || sha256.Sum256(after) != hash {
		t.Fatal("original video changed", e)
	}
}
