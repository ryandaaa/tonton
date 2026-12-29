package app

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

type popupFixturePlayer struct{ transactionFixturePlayer }

func (*popupFixturePlayer) Playing() bool { return false }

func requirePopupRect(t *testing.T, tt *ui.Tester, menu string, w, h int) ui.Rect {
	t.Helper()
	r, ok := tt.Find("Menu " + menu)
	if !ok || r.W <= 0 || r.H <= 0 {
		t.Fatalf("missing popup %s: %v; texts=%v", menu, r, tt.Texts())
	}
	if r.X < 0 || r.Y < 0 || r.X+r.W > float32(w)+1 || r.Y+r.H > float32(h)+1 {
		t.Fatalf("popup %s outside viewport %dx%d: %v", menu, w, h, r)
	}
	return r
}

func requireAboveCursor(t *testing.T, r ui.Rect, x, y float32) {
	t.Helper()
	gap := y - (r.Y + r.H)
	if gap < 1 || gap > 12 || x < r.X-1 || x > r.X+r.W+1 {
		t.Fatalf("popup must end immediately above cursor (%v,%v), got %v with gap %v", x, y, r, gap)
	}
}

func TestPlayerPopupsAnchorToClickAcrossZoom(t *testing.T) {
	for _, cfg := range []struct {
		w, h int
		zoom float32
		full bool
	}{
		{1280, 720, 1, false}, {1920, 1080, 1, true},
		{1440, 900, 1.25, false}, {1440, 900, 1.5, true},
		{800, 560, 1.5, false},
	} {
		t.Run(fmt.Sprintf("%dx%d-zoom%g-full%t", cfg.w, cfg.h, cfg.zoom, cfg.full), func(t *testing.T) {
			a := newApp(t.TempDir())
			a.p, a.now, a.loaded = &popupFixturePlayer{}, "fixture", true
			a.items[a.now] = film{Name: "Synthetic test"}
			a.Zoom, a.ReducedMotion, a.full = cfg.zoom, true, cfg.full
			a.Rate = 1
			tt := ui.NewTester(a.view, cfg.w, cfg.h)
			for _, menu := range []struct{ trigger, name, child string }{
				{"1×", "Playback tools", "Playback speed"},
				{"Audio & subtitles", "Audio & subtitles", "Subtitle appearance"},
			} {
				button, ok := tt.Find(menu.trigger)
				if !ok {
					t.Fatalf("missing trigger %s; %v", menu.trigger, tt.Texts())
				}
				// Click off-center to catch the old fixed offsets or
				// an approximation based on the button's center.
				x, y := button.X+button.W*.73, button.Y+button.H*.68
				tt.ClickAt(x, y)
				tt.Advance(250 * time.Millisecond)
				if !a.opened || a.menu != menu.name {
					t.Fatalf("click did not open %s: %v, %s", menu.name, a.opened, a.menu)
				}
				r := requirePopupRect(t, tt, menu.name, cfg.w, cfg.h)
				requireAboveCursor(t, r, x, y)
				// Stored content-space anchor, rather than hard-coded
				// pixel offsets, must survive switching to a taller submenu.
				anchorX, anchorY := a.x, a.y
				child := menu.child
				if child == "Playback speed" {
					child = "Speed 1×"
				}
				if err := tt.Click(child); err != nil {
					t.Fatal(err)
				}
				tt.Advance(250 * time.Millisecond)
				if a.menu != menu.child || a.x != anchorX || a.y != anchorY {
					t.Fatalf("submenu lost the original anchor: %s (%v,%v)", a.menu, a.x, a.y)
				}
				r = requirePopupRect(t, tt, menu.child, cfg.w, cfg.h)
				requireAboveCursor(t, r, x, y)
				tt.Key(0, ui.KeyEscape)
				if a.opened {
					t.Fatal("escape did not dismiss popup")
				}
			}
		})
	}
}

func TestPlayerContextPopupNearCursorAndEdges(t *testing.T) {
	a := newApp(t.TempDir())
	a.p, a.now, a.loaded = &popupFixturePlayer{}, "fixture", true
	a.items[a.now] = film{Name: "Synthetic test"}
	a.ReducedMotion = true
	tt := ui.NewTester(a.view, 1280, 720)
	tt.RightClickAt(420, 190)
	r := requirePopupRect(t, tt, "Audio & subtitles", 1280, 720)
	if math.Abs(float64(r.X-420)) > 2 || math.Abs(float64(r.Y-194)) > 2 {
		t.Fatalf("normal context popup not adjacent to cursor: %v", r)
	}
	tt.Key(0, ui.KeyEscape)
	tt.RightClickAt(1240, 520)
	r = requirePopupRect(t, tt, "Audio & subtitles", 1280, 720)
	requireAboveCursor(t, r, 1240, 520)
	if math.Abs(float64(r.X+r.W-1240)) > 2 {
		t.Fatalf("right-edge context menu must flip to the cursor, got %v", r)
	}
}

func TestAnchoredPopupPlacementLimits(t *testing.T) {
	for _, anchor := range [][2]float32{{0, 0}, {100, 100}, {299, 239}, {800, 900}, {-5, -5}} {
		p := anchoredPopup(300, 240, anchor[0], anchor[1], 340, 460)
		if p.left < 0 || p.width <= 0 || p.left+p.width > 300 || p.height <= 0 || p.inset < 0 || p.inset+p.height > 240 {
			t.Fatalf("invalid clamp at %v: %+v", anchor, p)
		}
	}
}
