//go:build linux && (amd64 || arm64)

package main

import (
	"testing"
	"time"
)

func TestRenderQualityLimits(t *testing.T) {
	for _, tc := range []struct{ quality, w, h int }{{videoQualityAuto, 1920, 1080}, {videoQualityPerformance, 1280, 720}, {videoQualityFull, 3840, 2160}} {
		w, h := surfaceSizeQuality(3840, 2160, tc.quality)
		if w != tc.w || h != tc.h {
			t.Fatalf("quality %d: %dx%d", tc.quality, w, h)
		}
		w, h = surfaceSizeQuality(8192, 4096, tc.quality)
		if w > tc.w || h > tc.h || w%16 != 0 {
			t.Fatalf("oversize or stride: %dx%d", w, h)
		}
	}
	// A quality option is a cap, not a request to upscale a small window.
	w, h := surfaceSizeQuality(800, 480, videoQualityFull)
	if w != 800 || h != 480 {
		t.Fatal("small window upscaled")
	}
}

func TestPlaybackHighResolutionFullRaster(t *testing.T) {
	matrixEnabled(t, "MEDIA_HIGHRES")
	advancedTest(t)
	d := t.TempDir()
	a, tt, _ := matrixOpen(t, d, matrixFixture(t, d, matrixCases[0], "3840x2160", 8))
	p := a.p.(*mpvPlayer)
	matrixSeek(t, a, tt, 5250*time.Millisecond)
	// Verify actual full 4K pixels without pretending the small headless
	// window is a physical 4K display. The native core renders to the same
	// aligned bitmap mailbox used by the UI.
	for _, tc := range []struct{ quality, w, h int }{{videoQualityFull, 3840, 2160}, {videoQualityPerformance, 1280, 720}, {videoQualityFull, 3840, 2160}} {
		if !p.SetRenderQuality(tc.quality) {
			t.Fatal("quality choice rejected")
		}
		target := uint64(tc.w)<<32 | uint64(tc.h)
		previous := p.frameCount.Load()
		p.target.Store(target)
		p.requestRedraw()
		deadline := time.Now().Add(8 * time.Second)
		var confirmed bool
		for time.Now().Before(deadline) {
			if p.Err() != nil {
				t.Fatal(p.Err())
			}
			p.frameMu.Lock()
			frame := p.latest
			if frame != nil && frame.Rect.Dx() == tc.w && frame.Rect.Dy() == tc.h && p.frameCount.Load() > previous {
				px := frame.RGBAAt(tc.w/2, tc.h/2)
				confirmed = px.B > 100 && int(px.B) > 2*int(px.R) && int(px.B) > 2*int(px.G)
			}
			budget := p.freeFrameBytes
			p.frameMu.Unlock()
			if budget < 0 || budget > maxFreeFrameBytes {
				t.Fatalf("free frame pool exceeded byte budget: %d", budget)
			}
			if confirmed && p.renderedTarget.Load() == target {
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
		if !confirmed || p.renderedTarget.Load() != target {
			t.Fatalf("no actual %dx%d blue raster: %+v", tc.w, tc.h, p.Diagnostics())
		}
		t.Logf("actual decoded 4K input, %dx%d output raster: %+v", tc.w, tc.h, p.Diagnostics())
	}
	if p.SetRenderQuality(-1) || p.SetRenderQuality(5) {
		t.Fatal("invalid resolution mode accepted")
	}
}

func TestAdvancedResolutionMenu(t *testing.T) {
	advancedTest(t)
	d := t.TempDir()
	a, tt, _ := matrixOpen(t, d, matrixFixture(t, d, matrixCases[0], "320x180", 12))
	p := a.p.(*mpvPlayer)
	p.Pause()
	waitAdvanced(t, a, tt, "paused and controls visible", func() bool { return !p.Playing() && a.loaded })
	click := func(label string) {
		t.Helper()
		if e := tt.Click(label); e != nil {
			t.Fatalf("click %s: %v %v", label, e, tt.Texts())
		}
		tt.Advance(200 * time.Millisecond)
	}
	click("1×")
	click("Video view")
	click("Resolution")
	click("Full display (up to 4K)")
	if p.RenderQuality() != videoQualityFull {
		t.Fatal("full quality not selected")
	}
	click("Performance (up to 720p)")
	if p.RenderQuality() != videoQualityPerformance || a.RenderQuality != videoQualityPerformance {
		t.Fatal("performance quality not selected")
	}
	path := a.now
	a.stop()
	reopened := newApp(d)
	defer reopened.stop()
	if reopened.RenderQuality != videoQualityPerformance || !reopened.openVideo(path, path) {
		t.Fatalf("quality not retained across restart: %d %s", reopened.RenderQuality, reopened.notice)
	}
	got, ok := reopened.p.(videoQualityControls)
	if !ok || got.RenderQuality() != videoQualityPerformance {
		t.Fatal("persisted resolution was not applied to new decoder")
	}
}
