package main

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"path/filepath"
	"regexp"
	"slices"
)

var categories = []string{"All", "Movies", "TV Shows", "Other"}
var year = regexp.MustCompile(`\b(19|20)\d\d\b`)

func kind(f film) string {
	if f.Ep != "" {
		return "TV Shows"
	}
	if f.Seconds >= 3600 || year.MatchString(f.Name) && f.Seconds >= 1200 {
		return "Movies"
	}
	return "Other"
}
func epIndex(v string) int { var n, i int; fmt.Sscanf(v, "S%dE%d", &n, &i); return n*1000 + i }
func (a *app) aggregate(k string) bool {
	return a.page == "Library" && a.query == "" && a.series == "" && a.items[k].Ep != ""
}
func (a *app) group(ids []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, k := range ids {
		f := a.items[k]
		if f.Ep != "" {
			if seen[f.Name] {
				continue
			}
			seen[f.Name] = true
		}
		out = append(out, k)
	}
	return out
}
func (s screen) libraryBar() {
	s.txt("Library", 26)
	ui.Row(s.c).AlignItems(ui.Center).Gap(9).Children(func() {
		active := s.filter
		if active == "" {
			active = "All"
		}
		if s.w < 610 {
			s.drop(active, "Type")
		} else {
			for _, v := range categories {
				b := ui.Column(s.c.Key(v)).Height(38).Justify(ui.Center).Padding(0, 9).Label(v).Focusable().Cursor(ui.CursorPointer).OnClick(func() { s.filter = v; s.offset = 0 })
				b.Children(func() {
					t := s.txt(v, 14)
					if v == active {
						t.Font("Bold")
						ui.Row(s.c).Absolute().Bottom(0).Left(9).Right(9).Height(2).Background(s.ink)
					} else if !b.Hovered() {
						t.TextColor(s.mut)
					}
				})
			}
		}
		ui.Column(s.c).Grow(1)
		label := "Any runtime"
		if s.limit > 0 {
			label = fmt.Sprintf("≤ %d min", s.limit)
		}
		s.drop(label, "Runtime")
	})
}
func (s screen) menuRow(label string, fn func()) {
	b := ui.Row(s.c.Key(label)).Height(36).Padding(0, 12).Radius(6).AlignItems(ui.Center).Label(label).Cursor(ui.CursorPointer).Focusable().OnClick(fn)
	if b.Hovered() {
		b.Background(s.soft)
	}
	b.Children(func() { s.txt(label, 14).Grow(1) })
}
func (s screen) empty() {
	c := s.c
	if s.scan {
		return
	}
	title, desc, action := "Start with a video", "Choose a folder to build your home screen from local frames.", "Open folder"
	fn := func() { s.choose(true) }
	if s.query != "" {
		title = "No matches"
		desc = "Try a shorter title or a folder name."
		action = "Clear search"
		fn = func() { s.query = "" }
	} else if s.page == "Library" && (s.limit > 0 || s.filter != "" && s.filter != "All") {
		title = "No videos fit these filters"
		desc = "Your full library is still here."
		action = "Reset filters"
		fn = func() { s.limit = 0; s.filter = "" }
	} else {
		switch s.page {
		case "Library":
			title = "Bring your videos together"
			desc = "Choose a folder. Your files stay where they are."
		case "Folders":
			title = "Choose a video folder"
			desc = "Browse your collection in its original folders."
		case "History":
			title = "Your first screening awaits"
			desc = "Videos you play will appear here by date."
			action = "Browse library"
			fn = func() { s.nav("Library") }
		case "Playlists":
			title = "Build a double feature"
			desc = "Your first three titles form the cover."
			action = "Browse library"
			fn = func() { s.nav("Library") }
			if len(s.Names) == 0 {
				desc = "Name a playlist, then add videos from the library."
				action = "New playlist"
				fn = func() { s.draft = ""; s.popup("New playlist", "", 210, 184) }
			}
		case "My List":
			title = "Save something for later"
			desc = "Use the bookmark on a video to keep it here."
			action = "Browse library"
			fn = func() { s.nav("Library") }
		}
	}
	if s.query != "" {
		desc = "No title or folder contains “" + s.query + "”."
	}
	s.scene()
	ui.Column(c).Gap(9).Padding(12, 0).Children(func() {
		s.txt(title, 25)
		ui.Text(c, desc).Font("Onest").FontSize(14).TextColor(s.mut)
		ui.Row(c).Gap(12).Padding(10, 0).Children(func() {
			z := s
			z.soft = s.ink
			z.ink = s.paper
			z.btn(action, fn)
			if action == "Open folder" {
				s.btn("Open file", func() { s.choose(false) })
			}
		})
	})
}
func (s screen) settings() {
	s.txt("Settings", 26)
	for _, v := range []struct {
		title, value string
		fn           func()
	}{
		{"Appearance", map[bool]string{true: "Light", false: "Dark"}[s.Light], func() { s.Light = !s.Light; s.theme(); s.save() }},
		{"Playback speed", fmt.Sprintf("%g×", s.Rate), func() { s.popup("Playback speed", "", s.w-190, 235) }},
		{"Library", "Refresh", s.refresh},
	} {
		ui.Row(s.c).AlignItems(ui.Center).Padding(8, 0).Children(func() { s.txt(v.title, 16).Grow(1); s.btn(v.value, v.fn) })
	}
	s.txt("Video folders", 19)
	if len(s.Roots) == 0 {
		s.txt("No folder selected", 14).TextColor(s.mut)
	}
	for _, root := range slices.Clone(s.Roots) {
		s.txt(filepath.Clean(root), 14).Tooltip(root)
	}
	s.btn("Add folder", func() { s.choose(true) })
}
