package app

import (
	"github.com/egoist/mygo/ui"
	"slices"
	"strings"
)

func (s screen) details(w float32) {
	a, c, k := s.app, s.c, s.chosen
	f := a.items[k]
	ui.Row(c).AlignItems(ui.Center).Children(func() { s.txt("Details", 21).Grow(1); s.icon("Close", func() { a.show = false }) })
	ui.Scroll(c.Key(k)).Grow(1).Basis(0).Gap(14).Children(func() {
		if src := a.art(k); src != nil {
			ui.Image(c, src).Size(w, w*.64).Fit(ui.Cover).Radius(10)
		}
		ui.Text(c, f.Name).Font("Bold").FontSize(24).TextColor(s.ink)
		s.txt(strings.TrimSpace(f.Ep+"    "+clock(f.Seconds)), 14).TextColor(s.mut)
		label := "Play"
		if a.Watched[k] {
			label = "Play again"
		} else if a.Pos[k] > 0 {
			label = "Resume"
		}
		unavailable := a.libraryPathUnavailable(k)
		if unavailable {
			s.txt("Source unavailable", 14).TextColor(s.mut)
		}
		ui.Row(c).Gap(8).Children(func() {
			primary := s
			primary.ink = s.paper
			primary.soft = s.ink
			if unavailable {
				primary.btn("Refresh", a.refresh)
			} else {
				primary.btn(label, func() { a.playVisible(k) })
			}
			icon := "My List"
			if slices.Contains(a.Saved, k) {
				icon = "Saved"
			}
			s.icon(icon, func() { a.Saved = toggle(a.Saved, k); a.save() })
			s.icon("Playlists", func() { x, _ := c.Size(); a.popup("Add to playlist", k, x-280, 240) })
		})
		n := 0
		for _, other := range a.folderSiblings(k) {
			if k == other {
				continue
			}
			if n == 0 {
				s.txt("In this folder", 18)
			}
			ui.Row(c.Key(other)).Gap(9).AlignItems(ui.Center).Children(func() {
				s.cover(other, 88, 54, false)
				s.txt(a.items[other].Name, 14).Grow(1).OnClick(func() { a.detail(other) })
			})
			n++
			if n == 6 {
				break
			}
		}
	})
}
func (s screen) saveButton(k string) {
	v := "Save to My List"
	if slices.Contains(s.Saved, k) {
		v = "Remove from My List"
	}
	s.menuRow(v, func() { s.Saved = toggle(s.Saved, k); s.save(); s.opened = false })
}
