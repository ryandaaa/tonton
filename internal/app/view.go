package app

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"time"
)

type screen struct {
	*app
	c                         *ui.Context
	bg, paper, soft, ink, mut ui.Color
	w                         float32
}

var icons = map[string]*ui.SVG{}

func init() {
	for n, d := range map[string]string{
		"Saved": "M6 3h12v18l-6-5-6 5ZM9 10l2 2 4-5", "Library": "M4 4v16M9 4v16M14 5l5 14", "Menu": "M3 5h18M3 12h18M3 19h18", "Home": "M3 10l9-8 9 8v11h-6v-7H9v7H3Z", "Movies": "M3 3H21V21H3ZM8 3v18M16 3v18M3 9h5M16 9h5M3 15h5M16 15h5", "TV Shows": "M3 6h18v14H3ZM8 2l4 4 4-4", "My List": "M6 3h12v18l-6-5-6 5Z", "History": "M3 11a9 9 0 1 1 2 7M3 5v6h6M12 7v6l4 2", "Folders": "M2 6h7l3 3h10v11H2Z", "Playlists": "M3 6h18M3 11h12M3 16h7M16 14v7l6-3.5Z", "Settings": "M2 7h5m5 0h10M7 5h5v4H7ZM2 17h10m5 0h5M12 15h5v4h-5Z", "Add": "M4 12h16M12 4v16", "Close": "M5 5l14 14M5 19L19 5", "Search": "M17 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0M15 15l6 6", "Theme": "M20 15A9 9 0 0 1 9 4A9 9 0 1 0 20 15Z", "Play": "M6 3l14 9-14 9Z", "Pause": "M8 4v16M16 4v16", "Back": "M16 4l-8 8 8 8", "Next": "M8 4l8 8-8 8", "Expand": "M3 9V3h6M15 3h6v6M3 15v6h6M15 21h6v-6", "More": "M4 12h1M11 12h1M18 12h1", "Check": "M5 12l4 4L19 6"} {
		icons[n] = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="` + d + `"/></svg>`))
	}
}
func (s screen) txt(v string, n float32) ui.Element {
	font := "Onest"
	if n >= 17 {
		font = "Bold"
	}
	return ui.Text(s.c, v).Font(font).FontSize(n).TextColor(s.ink).SingleLine().Ellipsis("…")
}
func (s screen) icon(n string, fn func()) {
	b := ui.Row(s.c.Key(n)).Size(40, 40).Radius(7).Center().Label(n).Tooltip(n).Cursor(ui.CursorPointer).Focusable().OnClick(fn)
	if b.Hovered() {
		b.Background(s.soft)
	}
	b.Children(func() { ui.Icon(s.c, icons[n]).Size(19, 19).TextColor(s.ink) })
}
func (s screen) btn(label string, fn func()) {
	s.button(label, func(ui.Element) { fn() })
}

// button keeps the original styling while letting anchored actions use the
// actual trigger geometry rather than a guessed offset from the window.
func (s screen) button(label string, fn func(ui.Element)) {
	b := ui.Row(s.c.Key(label)).Height(38).Radius(10).Padding(0, 15).AlignSelf(ui.Start).Center().Label(label).Cursor(ui.CursorPointer).Focusable().Background(s.soft)
	b.OnClick(func() { fn(b) })
	if b.Hovered() {
		b.Background(s.mut.Mix(s.soft, .72))
	}
	b.Children(func() { s.txt(label, 14) })
}

func (s screen) popupButton(label, menu string) {
	s.button(label, func(b ui.Element) {
		r := b.Bounds()
		x, y, over := b.PointerPosition()
		if !over {
			// Keyboard activation has no pointer position inside the trigger.
			x, y = r.W/2, r.H/2
		}
		s.popup(menu, "", r.X+x, r.Y+y)
	})
}
func (s screen) motionValue(b ui.Element, k string, on bool, d int) float32 {
	var v float32
	if on {
		v = 1
	}
	if s.ReducedMotion || s.c.Preferences().ReduceMotion {
		return v
	}
	return b.Animate(k, v, time.Duration(d)*time.Millisecond)
}
func (a *app) nav(n string) {
	a.page = n
	a.query = ""
	a.show = false
	a.folder = ""
	a.series = ""
	a.seriesKey = ""
	a.offset = 0
	a.limit = 0
	a.filter = ""
}
func (a *app) popup(n, k string, x, y float32) {
	a.menu = n
	a.opened = true
	a.subject = k
	a.x = x
	a.y = y
}
func (a *app) detail(k string) {
	if a.aggregate(k) {
		a.series = a.items[k].Name
		a.seriesKey = seriesIdentity(k, a.series)
		a.offset = 0
		a.show = false
		return
	}
	a.chosen = k
	a.show = true
}
func (a *app) view(c *ui.Context) {
	a.pollStateWrites(c)
	a.pollCompatibility(c)
	a.pollTrack(c)
	w, h := c.Size()
	z := a.Zoom
	if z < .75 || z > 2 {
		z = 1
	}
	limit := max(float32(.75), min(w*c.Zoom()/720, h*c.Zoom()/525))
	if effective := min(z, limit); c.Zoom() != effective {
		c.SetZoom(effective)
		w, h = c.Size()
	}
	s := screen{a, c, ui.Hex("#202735"), ui.Hex("#16181d"), ui.Hex("#272d38"), ui.Hex("#f1f4fa"), ui.Hex("#a6afbd"), w}
	if a.Light {
		s.bg, s.paper, s.soft, s.ink, s.mut = ui.Hex("#e1eaf5"), ui.Hex("#fafbfe"), ui.Hex("#edf0f6"), ui.Hex("#19202b"), ui.Hex("#657185")
	}
	focusSearch := false
	if !a.opened {
		if c.Shortcut(ui.Ctrl|ui.Shift, ui.KeyO) {
			a.choose(true)
		} else if c.Shortcut(ui.Ctrl, ui.KeyO) {
			a.openVideoDialog()
		}
		if c.Shortcut(ui.Ctrl, ui.KeyN) {
			a.draft = ""
			a.popup("Stream URL", "", w/2-134, h/2-145)
		}
		if a.p == nil && c.Shortcut(ui.Ctrl, ui.KeyF) {
			focusSearch = true
		}
	}
	if c.Shortcut(0, ui.KeyF11) {
		a.setFullscreen(!a.full)
	}
	if c.Shortcut(0, ui.KeyEscape) {
		if a.opened {
			a.opened = false
		} else if a.full {
			a.setFullscreen(false)
		} else if a.p != nil {
			s.exit()
		} else {
			a.show = false
		}
	}
	if a.p != nil {
		s.player()
		return
	}
	root := ui.Row(c).Fill().Background(s.bg).AlignItems(ui.Stretch).Padding(0, 6, 6, 0)
	wide := s.motionValue(root, "sidebar", a.Wide, 180)
	panel := s.motionValue(root, "details", a.show, 200)
	menu := s.motionValue(root, "menu", a.opened, 140)
	sw := a.sidebarLayoutWidth(w, wide)
	dock := w > 1110
	pw := a.detailsLayoutWidth(w, sw, dock)
	s.w = w - sw - 6 - 56
	if dock {
		s.w -= pw * panel
	}
	root.Children(func() {
		ui.Column(c.Key("navigation sidebar")).Width(sw).Shrink(0).Padding(16, 14, 12, 14).Gap(5).Clip().Children(func() {
			// Keep the hamburger beside the wordmark inside the same rail.
			// A constant internal header width avoids resizing the icon while
			// the rail animates; the parent clips the wordmark when collapsed.
			ui.Row(c.Key("sidebar heading")).Width(180).Height(43).Gap(8).AlignItems(ui.Center).Children(func() {
				s.icon("Menu", func() { a.Wide = !a.Wide; a.save() })
				if wide > 0 {
					ui.Image(c, brand).Size(110, 30).Shrink(0).TextColor(s.ink).Opacity(wide).Label("Tonton home").Focusable().Cursor(ui.CursorPointer).OnClick(func() { a.nav("Home") })
				}
			})
			ui.Column(c).Height(10)
			for _, n := range []string{"Home", "Library", "My List", "History", "Folders", "Playlists", "Settings"} {
				if n == "Settings" {
					ui.Column(c).Grow(1)
				}
				b := ui.Row(c.Key(n)).Height(44).Padding(0, 14).Gap(16).AlignItems(ui.Center).Radius(10).Clip().Focusable().Cursor(ui.CursorPointer).Label(n).Tooltip(n).OnClick(func() { a.nav(n) })
				if a.page == n {
					b.Background(s.paper)
				} else if b.Hovered() {
					b.Background(s.soft)
				}
				b.Children(func() {
					ui.Icon(c, icons[n]).Size(20, 20).Shrink(0).TextColor(s.ink)
					if wide > 0 {
						s.txt(n, 14).Width(104).Shrink(0).Opacity(wide)
					}
				})
			}
		})
		ui.Column(c).Grow(1).Basis(0).Clip().Radius(14).Background(s.paper).Padding(16, 28, 0).Gap(17).Children(func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Row(c).Height(43).Grow(1).Basis(0).Radius(23).AlignItems(ui.Center).Gap(10).Background(s.soft).Padding(0, 16).Children(func() {
					ui.Icon(c, icons["Search"]).Size(17, 17).TextColor(s.mut)
					input := ui.TextInput(c, &a.query).Font("Onest").Label("Search videos").Placeholder("Search movies, series and folders").Grow(1).Background(s.soft).TextColor(s.ink).BorderWidth(0)
					if focusSearch {
						input.Focus()
					}
					if input.Changed() {
						a.offset = 0
					}
				})
				s.icon("Add", func() { a.popup("Add video", "", w-300, 66) })
				s.icon("Theme", func() {
					if a.Light {
						a.setTheme("Dark")
					} else {
						a.setTheme("Light")
					}
				})
			})
			if a.stateWarning != "" {
				ui.Text(c, a.stateWarning).Label("Library settings warning").Font("Onest").FontSize(13).TextColor(s.mut).MaxLines(4)
			}
			if a.notice != "" {
				ui.Row(c).AlignItems(ui.Center).Children(func() {
					s.txt(a.notice, 13).Grow(1)
					if a.retryStream != "" {
						s.btn("Retry stream", a.retryCurrentStream)
					} else if a.retry != "" {
						s.btn("Compatibility copy", a.convert)
					}
					if a.cancel != nil {
						s.btn("Cancel", func() { a.cancel() })
					} else {
						s.icon("Close", func() { a.notice = ""; a.retry = ""; a.retryStream = "" })
					}
				})
			}
			ui.Scroll(c.Key(a.page+a.folder+a.series)).Grow(1).Basis(0).Gap(16).Padding(0, 0, 30, 0).Children(s.content)
		})
		if panel > 0 {
			host := ui.Row(c.Key("detail host")).Width(pw * panel).Shrink(0).Clip().AlignItems(ui.Stretch).Background(s.bg)
			if !dock {
				host.Absolute().Right(6).Top(0).Height(h - 6)
			}
			host.Children(func() {
				ui.Column(c).Width(pw).Shrink(0).Background(s.paper).Radius(14).Padding(20).Gap(16).Opacity(panel).Children(func() { s.details(pw - 40) })
			})
		}
		// The splitter hit areas overlap the seam without reserving pixels
		// or introducing a permanent decorative border.
		s.resizeSidebar(w, sw)
		if a.show && panel >= .99 {
			s.resizeDetails(w, sw, pw, dock)
		}
	})
	if menu > 0 {
		s.overlay(menu, w, h)
	}
}
func clock(sec float64) string { return fmt.Sprintf("%d:%02d", int(sec)/60, int(sec)%60) }
