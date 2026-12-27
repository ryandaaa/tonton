package main

import (
	"image"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func gripRect(t *testing.T, tt *ui.Tester, label string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok || r.W < 5 || r.H < 100 {
		t.Fatalf("missing resize grip %s: %+v", label, r)
	}
	return r
}

func dragGrip(t *testing.T, tt *ui.Tester, label string, dx float32) {
	t.Helper()
	r := gripRect(t, tt, label)
	x, y := r.X+r.W/2, r.Y+r.H*.6
	tt.Move(x, y)
	if tt.Cursor() != ui.CursorResizeEW {
		t.Fatalf("%s: no horizontal-resize cursor", label)
	}
	tt.Press(x, y)
	tt.Move(x+dx/2, y)
	tt.Frame()
	tt.Move(x+dx, y)
	tt.Release(x+dx, y)
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
}

func TestSidebarResizeAndPersist(t *testing.T) {
	dir := t.TempDir()
	a := newApp(dir)
	a.Wide = true
	a.ReducedMotion = true
	tt := ui.NewTester(a.view, 1440, 920)
	before := gripRect(t, tt, "Resize navigation sidebar")
	dragGrip(t, tt, "Resize navigation sidebar", 90)
	after := gripRect(t, tt, "Resize navigation sidebar")
	if math.Abs(float64(after.X-before.X-90)) > 2 || math.Abs(float64(a.SidebarWidth-298)) > 2 {
		t.Fatalf("navigation did not follow drag: before=%v after=%v width=%v", before, after, a.SidebarWidth)
	}
	a.chosen = "test"
	a.items[a.chosen] = film{Name: "Example"}
	a.show = true
	tt.Frame()
	r := gripRect(t, tt, "Resize details sidebar")
	dragGrip(t, tt, "Resize details sidebar", -75)
	next := gripRect(t, tt, "Resize details sidebar")
	if math.Abs(float64(next.X-r.X+75)) > 2 || math.Abs(float64(a.DetailsWidth-465)) > 2 {
		t.Fatalf("details did not follow drag: before=%v after=%v width=%v", r, next, a.DetailsWidth)
	}
	restored := newApp(dir)
	if restored.SidebarWidth != a.SidebarWidth || restored.DetailsWidth != a.DetailsWidth {
		t.Fatalf("sizes not persisted: left=%v right=%v", restored.SidebarWidth, restored.DetailsWidth)
	}
	// Collapse and reopen preserve the user's preferred expanded size.
	if err := tt.Click("Menu"); err != nil {
		t.Fatal(err)
	}
	if r := gripRect(t, tt, "Resize navigation sidebar"); math.Abs(float64(r.X-72)) > 2 {
		t.Fatalf("not collapsed: %v", r)
	}
	if err := tt.Click("Menu"); err != nil {
		t.Fatal(err)
	}
	if r := gripRect(t, tt, "Resize navigation sidebar"); math.Abs(float64(r.X-after.X)) > 2 {
		t.Fatalf("did not restore: %v", r)
	}
}

func TestSidebarGripBoundsAndOpaqueSurface(t *testing.T) {
	for _, light := range []bool{false, true} {
		for _, w := range []int{780, 1200, 1440} {
			a := newApp("")
			a.Wide, a.ReducedMotion, a.Light, a.show = true, true, light, true
			a.chosen = "test"
			a.items[a.chosen] = film{Name: "Example"}
			a.SidebarWidth, a.DetailsWidth = sidebarMax, detailsMax
			tt := ui.NewTester(a.view, w, 920)
			r := gripRect(t, tt, "Resize navigation sidebar")
			d := gripRect(t, tt, "Resize details sidebar")
			if d.X-r.X < 120 {
				t.Fatalf("panel boundaries overlap: %v %v", r, d)
			}
			// Sample every row of the two seams, including rounded corners.
			// A gap showing wallpaper is never acceptable, even under opacity animation.
			im := tt.Image()
			for _, span := range []ui.Rect{r, d} {
				for y := 0; y < im.Bounds().Dy()-7; y++ {
					for x := int(span.X); x < int(span.X+span.W); x++ {
						if !image.Pt(x, y).In(im.Bounds()) {
							t.Fatalf("seam offscreen: %d,%d", x, y)
						}
						if p := im.RGBAAt(x, y); p.A != 255 {
							t.Fatalf("non-opaque seam at %d,%d: %v (%d, light=%v)", x, y, p, w, light)
						}
					}
				}
			}
		}
	}
}

func TestSidebarZoomAndCollapsedDrag(t *testing.T) {
	a := newApp("")
	a.Zoom = 1.25
	tt := ui.NewTester(a.view, 1440, 920)
	dragGrip(t, tt, "Resize navigation sidebar", 150)
	if !a.Wide || a.SidebarWidth < sidebarMin || a.SidebarWidth > sidebarMax {
		t.Fatalf("collapsed drag did not expand at 125%% zoom: %v width=%v", a.Wide, a.SidebarWidth)
	}
	initial := a.SidebarWidth
	dragGrip(t, tt, "Resize navigation sidebar", 50)
	if math.Abs(float64(a.SidebarWidth-initial-40)) > 2 {
		t.Fatalf("drag displacement ignores interface zoom: %v -> %v", initial, a.SidebarWidth)
	}
}
