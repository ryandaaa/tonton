package main

import (
	"encoding/json"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSettings(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "library.json"), []byte(`{"Light":true,"Volume":0.75,"Rate":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	a := newApp(dir)
	if a.ThemeMode != "Light" {
		t.Fatal("legacy theme", a.ThemeMode)
	}
	a.nav("Settings")
	var zoom float32
	tt := ui.NewTester(func(c *ui.Context) { a.view(c); zoom = c.Zoom() }, 1400, 920)
	for _, label := range []string{"Dark", "125%", "Reduced motion", "1.5×"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err)
		}
		tt.Frame()
	}
	if a.ThemeMode != "Dark" || a.Light || a.Zoom != 1.25 || zoom != 1.25 || !a.ReducedMotion || a.Rate != 1.5 {
		t.Fatal(a.ThemeMode, a.Zoom, zoom, a.ReducedMotion, a.Rate)
	}
	b, err := os.ReadFile(filepath.Join(dir, "library.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved state
	if err = json.Unmarshal(b, &saved); err != nil || saved.Zoom != 1.25 || saved.ThemeMode != "Dark" || !saved.ReducedMotion {
		t.Fatal(saved, err)
	}
	if os.Getenv("SHOTS") != "" {
		a.Zoom = 0
		tt.Frame()
		tt.Frame()
		f, err := os.Create("/mnt/data/tonton_0_1_3_settings.png")
		if err != nil {
			t.Fatal(err)
		}
		if err = png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
}

func TestScaleLimitedByWindow(t *testing.T) {
	a := newApp("")
	a.Zoom = 2
	var zoom float32
	tt := ui.NewTester(func(c *ui.Context) { a.view(c); zoom = c.Zoom() }, 780, 560)
	for i := 0; i < 5; i++ {
		tt.Frame()
	}
	if zoom < 1 || zoom > 1.07 {
		t.Fatal("small window scale", zoom)
	}
}

func TestRenderQualityPreferenceRoundTrip(t *testing.T) {
	dir := t.TempDir()
	a := newApp(dir)
	if a.RenderQuality != videoQualityAuto || !a.selectRenderQuality(videoQualityFull) || a.selectRenderQuality(-1) {
		t.Fatal("wrong resolution default or validation")
	}
	restored := newApp(dir)
	if restored.RenderQuality != videoQualityFull || !restored.selectRenderQuality(videoQualityAuto) {
		t.Fatal("resolution preference not saved")
	}
	if got := newApp(dir).RenderQuality; got != videoQualityAuto {
		t.Fatal("Auto resolution reset not saved", got)
	}
	if advancedPlaybackAvailable() {
		restored.PlaybackBackend = "Advanced"
		restored.nav("Settings")
		tt := ui.NewTester(restored.view, 1400, 920)
		if err := tt.Click("Performance (up to 720p)"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if restored.RenderQuality != videoQualityPerformance {
			t.Fatal("settings preference did not update")
		}
	}
}

func TestSidebarWordmarkHierarchy(t *testing.T) {
	a := newApp("")
	tt := ui.NewTester(a.view, 1440, 920)
	if _, ok := tt.Find("Tonton home"); ok {
		t.Fatal("collapsed sidebar should show only hamburger")
	}
	if err := tt.Click("Menu"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(500 * time.Millisecond)
	menu, mok := tt.Find("Menu")
	logo, lok := tt.Find("Tonton home")
	search, sok := tt.Find("Search videos")
	if !mok || !lok || !sok {
		t.Fatal("expanded wordmark/search missing", tt.Texts())
	}
	if logo.X < menu.X+menu.W || logo.X+logo.W > search.X || math.Abs(float64((menu.Y+menu.H/2)-(search.Y+search.H/2))) > 6 {
		t.Fatalf("wrong wordmark hierarchy/alignment: menu=%v logo=%v search=%v", menu, logo, search)
	}
	if err := tt.Click("Tonton home"); err != nil {
		t.Fatal(err)
	}
	if a.page != "Home" {
		t.Fatal("sidebar logo not linked to home")
	}
	if err := tt.Click("Menu"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(500 * time.Millisecond)
	if _, ok := tt.Find("Tonton home"); ok {
		t.Fatal("wordmark remained after collapse")
	}
}
