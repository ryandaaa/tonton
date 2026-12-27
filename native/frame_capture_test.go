package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCaptureFrameWritesWithoutOverwrite(t *testing.T) {
	d := t.TempDir()
	path := filepath.Join(d, "frame.png")
	if e := writeCapturedFrame(path, &image.RGBA{Rect: image.Rect(0, 0, 10, 10)}); e == nil {
		t.Fatal("invalid raster accepted")
	}
	f := image.NewRGBA(image.Rect(0, 0, 3, 3))
	f.SetRGBA(1, 1, color.RGBA{R: 50, G: 120, B: 200, A: 255})
	if e := writeCapturedFrame(path, f); e != nil {
		t.Fatal(e)
	}
	output, e := os.Open(path)
	if e != nil {
		t.Fatal(e)
	}
	got, e := png.Decode(output)
	output.Close()
	if e != nil {
		t.Fatal(e)
	}
	r, g, b, _ := got.At(1, 1).RGBA()
	if r>>8 != 50 || g>>8 != 120 || b>>8 != 200 {
		t.Fatal("PNG pixel mismatch")
	}
	before, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	f.SetRGBA(1, 1, color.RGBA{R: 200, A: 255})
	if e = writeCapturedFrame(path, f); e == nil {
		t.Fatal("replaced existing frame")
	}
	after, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	if string(before) != string(after) {
		t.Fatal("existing frame changed")
	}
	if rows, e := os.ReadDir(d); e != nil || len(rows) != 1 {
		t.Fatal("temporary capture files remained", rows, e)
	}
	name := frameCaptureName("Title:/\\ <unsafe>?", 65*time.Second)
	if strings.ContainsAny(name, `/\:*?"<>|`) || !strings.HasSuffix(name, "00-01-05.png") {
		t.Fatal(name)
	}
}
