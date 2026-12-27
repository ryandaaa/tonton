package main

import "github.com/egoist/mygo/ui"

const (
	sidebarCollapsed float32 = 76
	sidebarDefault   float32 = 208
	sidebarMin       float32 = 188
	sidebarMax       float32 = 360
	detailsMin       float32 = 260
	detailsMax       float32 = 520
	centerMin        float32 = 420
)

func panelPreference(v, lo, hi float32) float32 {
	if !stateFinite(float64(v)) || v <= 0 {
		return 0
	}
	return min(hi, max(lo, v))
}

func (a *app) sidebarLimit(w float32) float32 {
	return max(sidebarMin, min(sidebarMax, w-centerMin-6))
}
func (a *app) sidebarLayoutWidth(w, motion float32) float32 {
	size := a.SidebarWidth
	if size == 0 {
		size = sidebarDefault
	}
	if a.sidebarDrag && a.Wide {
		motion = 1
	}
	size = min(size, a.sidebarLimit(w))
	return sidebarCollapsed + motion*(size-sidebarCollapsed)
}
func (a *app) detailsLimit(w, sw float32, dock bool) float32 {
	if dock {
		return max(detailsMin, min(detailsMax, w-sw-centerMin-6))
	}
	return max(detailsMin, min(detailsMax, w-sw-130-6))
}
func (a *app) detailsLayoutWidth(w, sw float32, dock bool) float32 {
	size := a.DetailsWidth
	if size == 0 {
		size = 340
		if dock {
			size = min(390, w*.30)
		}
	}
	return max(detailsMin, min(size, a.detailsLimit(w, sw, dock)))
}

func (s screen) panelGrip(name string, x float32) ui.Element {
	e := ui.Row(s.c.Key(name)).Absolute().Top(0).Bottom(6).Left(x - 4).Width(8).
		Cursor(ui.CursorResizeEW).Label(name).Role(ui.RoleSplitter).Focusable()
	// A small contrast change while interacting, no ornamental divider.
	if e.Hovered() || e.Pressed() {
		e.Background(s.mut.Mix(s.bg, .82))
	}
	return e
}
func (s screen) resizeSidebar(w, sw float32) {
	a := s.app
	grip := s.panelGrip("Resize navigation sidebar", sw)
	dx, _, held := grip.Dragged()
	old := a.SidebarWidth
	if grip.Shortcut(0, ui.KeyRight) {
		dx = 16
	} else if grip.Shortcut(0, ui.KeyLeft) {
		dx = -16
	}
	if grip.DoubleClicked() {
		a.SidebarWidth = 0
		a.save()
		s.c.Invalidate()
		return
	}
	if dx != 0 && (a.Wide || dx > 0) {
		if !a.Wide {
			a.Wide = true
		}
		a.SidebarWidth = max(sidebarMin, min(a.sidebarLimit(w), sw+dx))
		a.sidebarDrag = held
		s.c.Invalidate()
		if !held && a.SidebarWidth != old {
			a.save()
		}
	}
	if a.sidebarDrag && !held {
		a.sidebarDrag = false
		a.save()
		s.c.Invalidate()
	}
}
func (s screen) resizeDetails(w, sw, pw float32, dock bool) {
	a := s.app
	grip := s.panelGrip("Resize details sidebar", w-6-pw)
	dx, _, held := grip.Dragged()
	old := a.DetailsWidth
	if grip.Shortcut(0, ui.KeyRight) {
		dx = 16
	} else if grip.Shortcut(0, ui.KeyLeft) {
		dx = -16
	}
	if grip.DoubleClicked() {
		a.DetailsWidth = 0
		a.save()
		s.c.Invalidate()
		return
	}
	if dx != 0 {
		a.DetailsWidth = max(detailsMin, min(a.detailsLimit(w, sw, dock), pw-dx))
		a.detailsDrag = held
		s.c.Invalidate()
		if !held && a.DetailsWidth != old {
			a.save()
		}
	}
	if a.detailsDrag && !held {
		a.detailsDrag = false
		a.save()
		s.c.Invalidate()
	}
}
