package main

import (
	"fmt"
	"path/filepath"

	"github.com/egoist/mygo/ui"
)

func (a *app) setTheme(mode string) {
	if mode != "System" && mode != "Light" && mode != "Dark" {
		return
	}
	a.ThemeMode = mode
	if mode != "System" {
		a.Light = mode == "Light"
	}
	a.theme()
	a.save()
}

func (s screen) option(label string, active bool, fn func()) {
	bg, fg := s.soft, s.ink
	if active {
		bg, fg = s.ink, s.paper
	}
	b := ui.Row(s.c.Key("option "+label)).Height(40).Padding(0, 16).Radius(20).Background(bg).AlignItems(ui.Center).Label(label).Focusable().Cursor(ui.CursorPointer).OnClick(fn)
	if !active && b.Hovered() {
		b.Background(s.bg)
	}
	b.Children(func() { s.txt(label, 14).TextColor(fg) })
}

func (s screen) settingSection(title string, content func()) {
	ui.Column(s.c.Key("settings " + title)).Gap(12).Children(func() {
		s.txt(title, 20)
		content()
	})
}

func (s screen) settings() {
	c, a := s.c, s.app
	s.txt("Settings", 26)
	s.settingSection("Appearance", func() {
		s.txt("Theme", 15).TextColor(s.mut)
		ui.Row(c).Wrap().Gap(8).Children(func() {
			for _, mode := range []string{"System", "Light", "Dark"} {
				s.option(mode, a.ThemeMode == mode, func() { a.setTheme(mode) })
			}
		})
		s.txt("Interface scale", 15).TextColor(s.mut)
		ui.Row(c).Wrap().Gap(8).Children(func() {
			for _, n := range []int{0, 75, 80, 90, 100, 110, 125, 150, 175, 200} {
				z := float32(n) / 100
				label := fmt.Sprintf("%d%%", n)
				if n == 0 {
					label = "System"
				}
				s.option(label, a.Zoom == z, func() { a.Zoom = z; a.save() })
			}
		})
		s.txt(fmt.Sprintf("Effective scale %.0f%%", 100*c.Zoom()), 14).TextColor(s.mut)
		s.txt("Motion", 15).TextColor(s.mut)
		ui.Row(c).Gap(8).Children(func() {
			s.option("System motion", !a.ReducedMotion, func() { a.ReducedMotion = false; a.save() })
			s.option("Reduced motion", a.ReducedMotion, func() { a.ReducedMotion = true; a.save() })
		})
	})
	s.settingSection("Playback", func() {
		s.txt("Playback engine", 15).TextColor(s.mut)
		ui.Row(c).Wrap().Gap(8).Children(func() {
			s.option("System", a.PlaybackBackend == "System", func() { a.PlaybackBackend = "System"; a.save() })
			if advancedPlaybackAvailable() {
				s.option("Advanced (experimental)", a.PlaybackBackend == "Advanced", func() { a.PlaybackBackend = "Advanced"; a.save() })
			} else if a.PlaybackBackend == "Advanced" {
				s.txt("Advanced requires libmpv2", 14).TextColor(s.mut)
			}
		})
		if a.PlaybackBackend == "Advanced" {
			s.txt("Hardware decoding", 15).TextColor(s.mut)
			ui.Row(c).Gap(8).Children(func() {
				s.option("Auto", a.HardwareDecode == "Auto", func() { a.HardwareDecode = "Auto"; a.save() })
				s.option("Off", a.HardwareDecode == "Off", func() { a.HardwareDecode = "Off"; a.save() })
			})
			s.txt("Resolution", 15).TextColor(s.mut)
			ui.Row(c).Wrap().Gap(8).Children(func() {
				for mode, label := range videoQualityNames {
					s.option(label, a.RenderQuality == mode, func() {
						if !a.selectRenderQuality(mode) {
							a.notice = "Resolution unavailable."
						}
					})
				}
			})
		}
		s.txt("Default speed", 15).TextColor(s.mut)
		ui.Row(c).Wrap().Gap(8).Children(func() {
			for _, rate := range []float64{.75, 1, 1.25, 1.5, 2} {
				s.option(fmt.Sprintf("%g×", rate), a.Rate == rate, func() { a.Rate = rate; a.save() })
			}
		})
		ui.Row(c).AlignItems(ui.Center).Gap(14).Children(func() {
			s.txt("Volume", 15).TextColor(s.mut)
			if ui.Slider(c, &a.Volume, 0, 1).Width(180).Label("Default volume").Changed() {
				a.save()
			}
			s.txt(fmt.Sprintf("%.0f%%", a.Volume*100), 14)
		})
	})
	s.settingSection("Library", func() {
		ui.Row(c).Wrap().Gap(8).Children(func() {
			s.btn("Add folder", func() { a.choose(true) })
			s.btn("Add video", func() { a.choose(false) })
			s.btn("Refresh library", a.refresh)
		})
		if len(a.Roots) == 0 && len(a.Files) == 0 {
			s.txt("No local sources added", 14).TextColor(s.mut)
		}
		sources := append(append([]string{}, a.Roots...), a.Files...)
		for _, path := range sources {
			ui.Row(c.Key("source " + path)).AlignItems(ui.Center).Gap(12).Children(func() {
				s.txt(filepath.Clean(path), 14).Grow(1).Basis(0).Tooltip(path)
				s.btn("Remove", func() {
					a.Roots = remove(a.Roots, path)
					a.Files = remove(a.Files, path)
					a.save()
					a.watchLibrary()
					a.refresh()
				})
			})
		}
	})
}
