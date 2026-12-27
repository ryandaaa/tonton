package main

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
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
	b := ui.Row(s.c.Key(label)).Height(38).Radius(10).Padding(0, 15).AlignSelf(ui.Start).Center().Label(label).Cursor(ui.CursorPointer).Focusable().OnClick(fn).Background(s.soft)
	if b.Hovered() {
		b.Background(s.mut.Mix(s.soft, .72))
	}
	b.Children(func() { s.txt(label, 14) })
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
func (s screen) cover(k string, w, h float32, big bool) {
	c := s.c
	f := s.items[k]
	grouped := s.aggregate(k)
	unavailable := s.libraryPathUnavailable(k) && !grouped
	canPlay := !unavailable && !grouped
	b := ui.Column(c.Key("art"+k)).Size(w, h).Clip().Background(s.soft).Justify(ui.End).Label("Details " + f.Name).Focusable().Cursor(ui.CursorPointer).OnClick(func() { s.detail(k) })
	if !big {
		b.Radius(8)
	}
	if b.RightClicked() {
		r := b.Bounds()
		x, y, _ := b.PointerPosition()
		s.popup("Actions", k, r.X+x, r.Y+y)
	}
	zoom := 1 + .035*s.motionValue(b, "over", b.Hovered(), 170)
	b.Children(func() {
		if src := s.artVariant(k, big && max(w, h) > 600); src != nil {
			ui.Image(c, src).Absolute().Top(0).Left(0).Size(w, h).Fit(ui.Cover).Scale(zoom, zoom)
		}
		if big {
			ui.Row(c).Absolute().Top(0).Left(0).Size(w, h).Gradient(ui.Transparent, ui.RGBA(0, 0, 0, .84), 180)
			pad := min(30, w*.06)
			ui.Column(c).Absolute().Bottom(0).Left(0).Width(w).Padding(pad).Gap(12).Children(func() {
				if w > 480 && h > 260 {
					s.txt(f.Name, min(52, min(h*.145, w*1.45/float32(max(15, len([]rune(f.Name))))))).Font("Bold").TextColor(ui.Hex("#ffffff"))
				} else {
					s.txt(f.Name, min(25, w*.066)).Font("Bold").TextColor(ui.Hex("#ffffff"))
				}
				if h > 260 && w > 350 {
					ui.Row(c).Gap(10).Children(func() {
						z := s
						z.ink = ui.Hex("#16181d")
						z.soft = ui.Hex("#ffffff")
						if canPlay {
							if s.page == "Library" && s.series != "" && s.query == "" {
								label := "Play"
								if s.seriesContinue(s.visibleLibraryIDs()) != "" {
									label = "Continue"
								}
								z.btn(label, func() { s.startSeriesQueue("", true) })
							} else {
								z.btn("Play", func() { s.playVisible(k) })
							}
						}
						if unavailable {
							z.txt("Source unavailable", 13).TextColor(ui.Hex("#ffffff"))
						}
						z.ink = ui.Hex("#ffffff")
						z.soft = ui.RGBA(10, 12, 16, .68)
						z.btn("More info", func() { s.detail(k) })
					})
				}
			})
		} else if unavailable {
			ui.Row(c).Absolute().Left(6).Bottom(6).Radius(5).Background(ui.RGBA(0, 0, 0, .72)).Padding(4, 8).Children(func() {
				s.txt("Unavailable", 12).TextColor(ui.Hex("#ffffff"))
			})
		} else if canPlay && b.Hovered() {
			ui.Row(c).Absolute().Right(9).Bottom(9).Radius(20).Background(ui.RGBA(0, 0, 0, .7)).Children(func() { z := s; z.ink = ui.Hex("#ffffff"); z.icon("Play", func() { s.playVisible(k) }) })
		}
		if !grouped && !s.Watched[k] && f.Seconds > 0 && s.Pos[k] > 0 {
			ui.Row(c).Absolute().Left(0).Bottom(0).Width(w * min(1, float32(s.Pos[k]/f.Seconds))).Height(4).Background(ui.Hex("#ffffff"))
		}
	})
}
func (s screen) grid(ids []string) {
	n := s.columns()
	w := (s.w - float32(n-1)*14) / float32(n)
	for i := 0; i < len(ids); i += n {
		ui.Row(s.c).Gap(14).Children(func() {
			for _, k := range ids[i:min(len(ids), i+n)] {
				f := s.items[k]
				ui.Column(s.c.Key(k)).Width(w).Gap(6).Children(func() {
					s.cover(k, w, w*.54, false)
					s.txt(f.Name, 15).Tooltip(f.Name)
					v := f.Ep
					if s.aggregate(k) {
						stat := s.seriesCardInfo(k)
						v = fmt.Sprintf("%d episodes", stat.count)
						if stat.count == 1 {
							v = "1 episode"
						}
						if stat.duplicate {
							v += "  " + filepath.Base(filepath.Dir(stat.folder)) + "/" + filepath.Base(stat.folder)
						}
					}
					if !s.aggregate(k) && s.Watched[k] {
						v += "    Watched"
					} else if f.Seconds > 0 && !s.aggregate(k) {
						if s.Pos[k] > 0 {
							v += fmt.Sprintf("    %.0fm left", math.Ceil(max(0, f.Seconds-s.Pos[k])/60))
						} else {
							v += "    " + clock(f.Seconds)
						}
					}
					s.txt(strings.TrimSpace(v), 12).TextColor(s.mut)
				})
			}
		})
	}
}
func (s screen) content() {
	a, c := s.app, s.c
	ids := a.visibleLibraryIDs()
	if len(ids) > 30 {
		if a.offset >= len(ids) {
			a.offset = 0
		}
		total := len(ids)
		ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
			s.txt(fmt.Sprintf("%d–%d of %d", a.offset+1, min(a.offset+30, total), total), 13)
			s.icon("Back", func() { a.offset = max(0, a.offset-30) })
			s.icon("Next", func() {
				if a.offset+30 < total {
					a.offset += 30
				}
			})
		})
		ids = ids[a.offset:min(total, a.offset+30)]
	} else {
		a.offset = 0
	}
	if a.scan {
		s.txt("Reading videos…", 13)
	}
	if a.query != "" {
		s.txt("Search results", 23)
	} else {
		switch a.page {
		case "Home":
			if len(ids) > 0 {
				h := max(300, s.w*.34)
				w := s.w
				if len(ids) >= 3 {
					w *= .68
				}
				ui.Row(c).Height(h).Clip().Radius(10).Children(func() {
					s.cover(ids[0], w, h, true)
					if len(ids) >= 3 {
						ui.Column(c).Children(func() {
							for _, k := range ids[1:3] {
								s.cover(k, s.w-w, h/2, true)
							}
						})
					}
				})
				var next []string
				for _, k := range a.Recent {
					if _, ok := a.items[k]; ok && a.Pos[k] > 0 && !a.Watched[k] {
						next = append(next, k)
						if len(next) >= s.columns() {
							break
						}
					}
				}
				if len(next) > 0 {
					s.txt("Continue watching", 23)
					s.grid(next[:min(len(next), s.columns())])
				}
				s.txt("Recently added", 23)
			}
		case "Settings":
			s.settings()
			return
		case "Library", "Folders":
			tv := a.page == "Library"
			if tv && a.series == "" {
				s.libraryBar()
				if len(ids) > 0 {
					s.grid(ids)
					return
				}
				s.empty()
				return
			}

			if !tv && a.folder == "" {
				s.txt(a.page, 25)
				for _, k := range ids {
					v := filepath.Dir(k)
					ui.Row(c.Key(v)).Gap(20).AlignItems(ui.Center).Children(func() {
						s.cover(k, 184, 96, false)
						s.btn(filepath.Base(v), func() {
							a.folder = v
							a.offset = 0
						})
					})
				}
				if len(ids) > 0 {
					return
				}
			} else {
				s.btn("Back to "+a.page, func() { a.series = ""; a.seriesKey = ""; a.folder = ""; a.offset = 0 })
				if tv && len(ids) > 0 {
					all := a.visibleLibraryIDs()
					// Header/series queue stay independent of the displayed page.
					hero := all[0]
					if resume := a.seriesContinue(all); resume != "" {
						hero = resume
					}
					s.cover(hero, s.w, max(288, s.w*.31), true)
					s.txt("Episodes", 22)
					last := ""
					for _, k := range ids {
						f := a.items[k]
						season := strings.Split(f.Ep, "E")[0]
						if season != last {
							s.txt("Season "+strconv.Itoa(epIndex(f.Ep)/1000), 17)
							last = season
						}
						ui.Row(c.Key(k)).AlignItems(ui.Center).Gap(14).Children(func() {
							s.cover(k, 160, 88, false)
							s.txt(episodeDisplayName(k, f.Ep), 15).Grow(1).Tooltip(filepath.Base(k))
							if a.Watched[k] {
								s.txt("Watched", 12).TextColor(s.mut)
							}
							if !a.libraryPathUnavailable(k) {
								s.icon("Play", func() { a.startSeriesQueue(k, false) })
							}
						})
					}
					return
				}
			}
		case "Playlists":
			s.txt("Playlists", 25)
			if len(a.Names) == 0 {
				s.empty()
				return
			}
			ui.Row(c).Gap(10).Children(func() {
				s.btn("New playlist", func() { a.draft = ""; a.popup("New playlist", "", 220, 145) })
				if len(a.Names) > 0 {
					s.drop(a.collection, "Playlists")
					s.icon("More", func() { a.popup("Playlist options", a.collection, s.w-280, 200) })
				}
			})
			if len(ids) > 0 {
				ui.Row(c).Radius(10).Clip().Children(func() {
					n := min(len(ids), 3)
					for _, k := range ids[:n] {
						s.cover(k, s.w/float32(n), 230, true)
					}
				})
				s.btn("Play all", func() { a.startPlaylist("") })
			}
		case "History":
			s.txt("History", 25)
			last := ""
			for _, k := range ids {
				day := time.Unix(a.When[k], 0).Format("Mon, 2 Jan 2006")
				if day != last {
					s.txt(day, 18)
					last = day
				}
				ui.Row(c.Key(k)).AlignItems(ui.Center).Gap(16).Children(func() {
					s.cover(k, 160, 86, false)
					s.txt(a.items[k].Name, 16).Grow(1)
					if !a.libraryPathUnavailable(k) {
						s.icon("Play", func() { s.play(k) })
					}
					s.icon("Close", func() { a.Recent = remove(a.Recent, k); a.save() })
				})
			}
			if len(ids) > 0 {
				return
			}
		default:
			s.txt(a.page, 25)
		}
	}
	if len(ids) == 0 {
		s.empty()
		return
	}
	s.grid(ids)
}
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
func (s screen) overlay(t, w, h float32) {
	a, c, k := s.app, s.c, s.subject
	if a.opened {
		ui.Row(c).Absolute().Left(0).Top(0).Size(w, h).OnClick(func() { a.opened = false })
	}
	popupW, popupH := float32(268), float32(290)
	if a.menu == "Playback information" {
		// Diagnostic data is a list, not an action menu; show the frame
		// counters together when the available display height permits.
		popupW, popupH = min(340, w-16), min(460, h-16)
	}
	box := ui.Column(c.Key("popup")).Absolute().Left(max(8, min(w-popupW-8, a.x))).Top(max(8, min(h-popupH-12, a.y))).Width(popupW).MaxHeight(popupH).Background(s.paper).Radius(12).Padding(8).Gap(4).Shadow(0, 5, 24, 0, ui.RGBA(0, 0, 0, .3)).Translate(0, -7*(1-t)).Opacity(t)
	box.Children(func() {
		if a.menu == "Stream URL" || a.menu == "New playlist" {
			s.txt(a.menu, 17).Margin(6)
		}
		ui.Scroll(c.Key(a.menu)).MaxHeight(popupH - 22).Gap(1).Children(func() {
			item := func(label string, fn func()) { s.menuRow(label, func() { a.opened = false; fn(); a.save() }) }
			switch a.menu {
			case "Add video":
				item("Stream URL", func() { a.draft = ""; a.popup("Stream URL", "", a.x, a.y) })
				item("Open video", a.openVideoDialog)
				item("Open folder", func() { a.choose(true) })
				item("Refresh", a.refresh)
			case "Stream URL":
				ui.TextInput(c, &a.draft).Label("Video URL").AutoFocus().Placeholder("https://").Height(40).Background(s.soft).TextColor(s.ink).Font("Onest")
				item("Open stream", func() {
					v := strings.TrimSpace(a.draft)
					a.draft = ""
					if !strings.HasPrefix(v, "https://") && !strings.HasPrefix(v, "http://") {
						a.notice = "Enter an HTTP or HTTPS video URL"
						return
					}
					a.play(v)
				})
			case "Type":
				for _, n := range categories {
					item(n, func() { a.filter = n; a.offset = 0 })
				}
			case "Sort":
				for _, mode := range librarySortOptions {
					item(mode, func() { a.librarySort = mode; a.offset = 0 })
				}
			case "Runtime":
				for _, n := range []int{0, 100, 120, 150} {
					l := "Any runtime"
					if n > 0 {
						l = strconv.Itoa(n) + " min or less"
					}
					item(l, func() { a.limit = n; a.offset = 0 })
				}
			case "Audio & subtitles":
				if job := a.trackJob; a.trackJobCurrent(job) {
					if job.ctx.Err() == nil {
						item("Cancel audio preparation", a.requestTrackCancel)
					} else {
						s.txt("Canceling audio preparation…", 13).TextColor(s.mut)
					}
				}
				if a.advanced() != nil {
					item("Audio tracks", func() { a.popup("Audio track list", "", a.x, a.y) })
					if _, ok := a.p.(audioOutputControls); ok {
						item("Audio output", func() { a.popup("Audio output list", "", a.x, a.y) })
					}
					item("Subtitle tracks", func() { a.popup("Subtitle track list", "", a.x, a.y) })
					if a.trackJob == nil && a.compatibilityJob == nil {
						item("Choose audio file…", a.switchAudio)
					}
				} else if a.trackJob == nil && a.compatibilityJob == nil {
					item("Prepare custom audio copy…", a.switchAudio)
				}
				if a.externalAudioSelected() {
					item("Use original audio", a.originalAudio)
				}
				item("Choose subtitle file…", a.chooseSubtitle)
				if a.subtitlePath != "" && a.advanced() == nil {
					item("Turn subtitles off", a.subtitlesOff)
				}
				item("Sync", func() { a.popup("Track sync", "", a.x, a.y) })
				item("Subtitle appearance", func() { a.popup("Subtitle appearance", "", a.x, a.y) })
				if _, ok := a.p.(diagnosticPlayer); ok {
					item("Playback information", func() { a.popup("Playback information", "", a.x, a.y) })
				}
			case "Audio track list":
				s.trackMenu("audio")
			case "Audio output list":
				s.audioOutputMenu()
			case "Subtitle track list":
				s.trackMenu("sub")
			case "Track sync":
				s.syncMenu()
			case "Subtitle appearance":
				s.subtitleAppearanceMenu()
			case "Playback information":
				s.playbackDiagnosticMenu()
			case "Playback tools":
				s.transportMenu()
			case "Video view":
				s.videoViewMenu()
			case "Video aspect":
				s.videoAspectMenu()
			case "Render quality":
				s.videoQualityMenu()
			case "Chapters":
				s.chapterMenu()
			case "Loop range":
				s.loopMenu()
			case "Playback speed":
				s.speedMenu()
			case "Actions":
				if a.aggregate(k) {
					item("Open series", func() { a.detail(k) })
					item("Play episodes", func() { a.detail(k); a.startSeriesQueue("", true) })
					break
				}
				if a.libraryPathUnavailable(k) {
					item("Refresh library", a.refresh)
				} else {
					item("Play", func() { a.playVisible(k) })
					if a.Pos[k] > 0 {
						item("Play from start", func() { a.playFromStart(k) })
					}
				}
				if a.Watched[k] {
					item("Mark as unwatched", func() { a.markWatched(k, false) })
				} else {
					item("Mark as watched", func() { a.markWatched(k, true) })
					if a.Pos[k] > 0 {
						item("Clear progress", func() { a.markWatched(k, false) })
					}
				}
				s.saveButton(k)
				item("Add to playlist", func() { a.popup("Add to playlist", k, a.x, a.y) })
				if a.page == "Playlists" && a.query == "" {
					rows := a.Lists[a.collection]
					if idx := slices.Index(rows, k); idx >= 0 {
						if !a.libraryPathUnavailable(k) {
							item("Play from here", func() { a.startPlaylist(k) })
						}
						if idx > 0 {
							item("Move up", func() { a.movePlaylistItem(k, -1) })
							item("Move to front", func() { a.Lists[a.collection] = append([]string{k}, remove(a.Lists[a.collection], k)...) })
						}
						if idx+1 < len(rows) {
							item("Move down", func() { a.movePlaylistItem(k, 1) })
						}
						item("Remove from playlist", func() { a.Lists[a.collection] = remove(a.Lists[a.collection], k) })
					}
				}
			case "New playlist":
				ui.TextInput(c, &a.draft).Label("Name").AutoFocus().Placeholder("Playlist name").Height(40).Background(s.soft).TextColor(s.ink).Font("Onest")
				item("Create", func() {
					if !a.createPlaylist(a.draft, k) {
						a.popup("New playlist", k, a.x, a.y)
					}
				})
			case "Playlist options":
				item("Rename playlist", func() { a.draft = k; a.popup("Rename playlist", k, a.x, a.y) })
				item("Delete playlist", func() { a.popup("Delete playlist", k, a.x, a.y) })
			case "Rename playlist":
				ui.TextInput(c, &a.draft).Label("Name").AutoFocus().Height(40).Background(s.soft).TextColor(s.ink).Font("Onest")
				item("Save", func() {
					if !a.renamePlaylist(k, a.draft) {
						a.popup("Rename playlist", k, a.x, a.y)
					}
				})
			case "Delete playlist":
				s.txt("Delete "+k+"?", 16).Padding(8)
				item("Delete", func() { a.deletePlaylist(k) })
				item("Cancel", func() {})
			case "Playlists", "Add to playlist":
				if a.menu == "Add to playlist" {
					item("New playlist", func() { a.draft = ""; a.popup("New playlist", k, a.x, a.y) })
				}
				for _, n := range a.Names {
					item(n, func() {
						if k == "" {
							a.collection = n
							a.offset = 0
						} else {
							a.Lists[n] = add(a.Lists[n], k)
						}
					})
				}
			}
		})
	})
}
func (s screen) exit() {
	s.clearQueue()
	s.stop()
	if s.full && s.win != nil {
		s.win.SetFullScreen(false)
		s.full = false
	}
}
func (s screen) player() {
	a, c, p := s.app, s.c, s.p
	a.pollBackendNotice()
	a.advancedShortcuts(c)
	if e := p.Err(); e != nil {
		a.failed(a.now, e)
		s.exit()
		c.Invalidate()
		return
	}
	if p.Ready() && !a.loaded {
		a.loaded = true
		a.motion = c.Now()
		if advanced := a.advanced(); advanced != nil {
			advanced.SubtitleAppearance(a.SubStyle)
			if a.pendingSidecar != "" {
				path := a.pendingSidecar
				a.pendingSidecar = ""
				a.loadSidecar(path)
			}
		}
		p.SetRate(a.Rate)
		if a.pausedOnLoad {
			p.Pause()
			a.pausedOnLoad = false
		}
		if a.now != "" && !a.Watched[a.now] && a.Pos[a.now] > 0 {
			p.Seek(time.Duration(a.Pos[a.now] * 1e9))
		}
	}
	if p.Ended() && a.loaded {
		if !a.advanceQueue() {
			// A missing next source must not silently consume more entries.
			s.exit()
		}
		c.Invalidate()
		return
	}
	s.ink = ui.Hex("#ffffff")
	s.soft = ui.RGBA(29, 32, 41, .85)
	togglePlay := func() {
		if p.Playing() {
			p.Pause()
		} else {
			p.Play()
		}
		a.motion = c.Now()
	}
	if !a.opened && c.Shortcut(0, ui.KeyEnter) {
		a.setFullscreen(!a.full)
	}
	if !a.opened && c.Shortcut(0, ui.KeySpace) {
		togglePlay()
	}
	if !a.opened && c.Shortcut(0, ui.KeyN) && a.navigateQueue(true, true) {
		c.Invalidate()
		return
	}
	if !a.opened && c.Shortcut(0, ui.KeyP) && a.navigateQueue(false, true) {
		c.Invalidate()
		return
	}
	if !a.opened {
		if c.Shortcut(0, ui.KeyBracketLeft) {
			a.adjustSubtitleDelay(-500 * time.Millisecond)
		}
		if c.Shortcut(0, ui.KeyBracketRight) {
			a.adjustSubtitleDelay(500 * time.Millisecond)
		}
		if c.Shortcut(ui.Alt, ui.KeyBracketLeft) {
			a.adjustAudioDelay(-100 * time.Millisecond)
		}
		if c.Shortcut(ui.Alt, ui.KeyBracketRight) {
			a.adjustAudioDelay(100 * time.Millisecond)
		}
	}
	if !a.opened && c.Shortcut(0, ui.KeyUp) {
		a.setPlayerVolume(a.Volume + .05)
	}
	if !a.opened && c.Shortcut(0, ui.KeyDown) {
		a.setPlayerVolume(a.Volume - .05)
	}
	if !a.opened && c.Shortcut(0, ui.KeyM) {
		a.toggleMute()
	}
	if _, ok := p.(displayedFrameCapturer); ok && !a.opened && c.Shortcut(ui.Shift, ui.KeyS) {
		a.saveDisplayedFrame()
	}
	secs, d := p.Position().Seconds(), p.Duration().Seconds()
	jump := func(sec float64, relative bool) {
		now := time.Now()
		base := a.seekBase(secs, now)
		target := seekTarget(sec, d)
		var delta *float64
		if relative {
			change := target - base
			delta = &change
		}
		p.Seek(time.Duration(target * 1e9))
		a.seekHUD(target, delta, now)
		a.motion = c.Now()
	}
	step := func(seconds float64) {
		jump(a.seekBase(secs, time.Now())+seconds, true)
	}
	if !a.opened && c.Shortcut(0, ui.KeyLeft) {
		step(-10)
	}
	if !a.opened && c.Shortcut(0, ui.KeyRight) {
		step(10)
	}
	if time.Since(a.last) > 5*time.Second && a.loaded && a.now != "" {
		a.recordPlaybackProgress(a.now, secs, false)
		a.last = time.Now()
		a.save()
	}
	root := ui.Column(c).Fill().Background(ui.Hex("#000000"))
	x, y, over := root.PointerPosition()
	if over && (x != a.mx || y != a.my) {
		a.mx = x
		a.my = y
		a.motion = c.Now()
	}
	_, h := c.Size()
	buffering, bufferPercent := false, -1
	if stream, ok := p.(bufferingPlayer); ok {
		buffering, bufferPercent = stream.Buffering()
	}
	visible := !p.Playing() || buffering || a.opened || c.Now().Sub(a.motion) < 3*time.Second || over && (y < 96 || y > h-115)
	alpha := s.motionValue(root, "chrome", visible, 160)
	root.Children(func() {
		video := p.Surface(c, s.w, h).OnClick(togglePlay)
		if video.RightClicked() {
			a.popup("Audio & subtitles", "", x, y)
		}
		if a.full && !visible && !a.opened && alpha <= 0 {
			video.Cursor(ui.CursorNone)
		}
		if buffering || !a.loaded && time.Since(a.last) > 350*time.Millisecond {
			text := "Opening video…"
			if buffering {
				text = "Buffering…"
				if bufferPercent >= 0 {
					text = fmt.Sprintf("Buffering %d%%", bufferPercent)
				}
			}
			ui.Row(c).Absolute().Top(0).Left(0).Size(s.w, h).Center().Children(func() {
				ui.Row(c).Radius(10).Background(ui.RGBA(0, 0, 0, .72)).Padding(10, 18).Children(func() { s.txt(text, 16).TextColor(ui.Hex("#ffffff")) })
			})
		}
		if a.advanced() == nil {
			if sub := a.activeSubtitle(p.Position() - a.subtitleDelay); sub != "" {
				style := a.SubStyle
				bottom := max(float32(20), h*float32(100-style.Position)/100)
				if alpha > 0 {
					bottom = max(bottom, 112)
				}
				bg := ui.RGBA(0, 0, 0, .78)
				if style.Background == "#00000000" {
					bg = ui.Transparent
				} else if style.Background == "#80000000" {
					bg = ui.RGBA(0, 0, 0, .5)
				}
				ui.Row(c).Absolute().Left(0).Bottom(bottom).Width(s.w).Center().Children(func() {
					ui.Column(c).MaxWidth(s.w-40).Background(bg).Radius(5).Padding(5, 12).AlignItems(ui.Center).Gap(2).Children(func() {
						for _, line := range strings.Split(sub, "\n") {
							ui.Text(c, line).Font("Bold").FontSize(float32(style.Size) * .55).TextColor(ui.Hex(style.Color)).TextAlign(ui.Center)
						}
					})
				})
			}
		}
		if alpha > 0 {
			ui.Row(c).Absolute().Top(0).Left(0).Width(s.w).Height(96).Gradient(ui.RGBA(0, 0, 0, .85), ui.Transparent, 180).AlignItems(ui.Center).Padding(0, 30).Gap(16).Opacity(alpha).Children(func() { s.icon("Back", s.exit); s.txt(a.items[a.now].Name, 20).Grow(1) })
			ui.Column(c).Grow(1)
			ui.Column(c).Absolute().Left(0).Bottom(0).Width(s.w).Gradient(ui.Transparent, ui.RGBA(0, 0, 0, .9), 180).Padding(42, 35, 24, 35).Opacity(alpha).Gap(10).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(14).Children(func() {
					s.txt(clock(secs), 14)
					a.seek = secs
					if ui.Slider(c, &a.seek, 0, math.Max(d, 1)).Grow(1).Label("Seek").Changed() {
						jump(a.seek, false)
					}
					s.txt(clock(d), 14)
				})
				ui.Row(c).Gap(14).AlignItems(ui.Center).Children(func() {
					s.btn("−10", func() { step(-10) })
					n := "Play"
					if p.Playing() {
						n = "Pause"
					}
					s.icon(n, togglePlay)
					s.btn("+10", func() { step(10) })
					s.txt("Volume", 13)
					beforeVolume := a.Volume
					if ui.Slider(c, &a.Volume, 0, 1).Width(115).Changed() {
						if beforeVolume > 0 {
							a.lastAudibleVolume = beforeVolume
						}
						a.setPlayerVolume(a.Volume)
					}
					ui.Column(c).Grow(1)
					s.btn(fmt.Sprint(a.Rate, "×"), func() { a.popup("Playback tools", "", s.w-435, h-302) })
					s.btn("Audio & subtitles", func() { a.popup("Audio & subtitles", "", s.w-290, h-390) })
					s.icon("Expand", func() { a.setFullscreen(!a.full) })
				})
			})
		}
		s.drawHUD(s.w, h)
		s.drawPlayerNotice()
		if a.opened {
			s.paper = ui.Hex("#202735")
			s.soft = ui.Hex("#303847")
			s.ink = ui.Hex("#f1f4fa")
			s.mut = ui.Hex("#a6afbd")
			s.overlay(1, s.w, h)
		}
	})
	c.After(time.Millisecond * 100)
}

var brand = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 183 48" fill="currentColor">` +
	`<g transform="translate(7 0) skewX(-12)"><path d="M5 7L16 4V15H24V23H16V33Q16 38 23 35V43Q5 48 5 34V23H1V15H5Z"/><path fill-rule="evenodd" d="M40 14A16 15.5 0 1 1 39.99 14M40 23A5.5 6.5 0 1 0 40.01 23"/><path d="M58 15H69V19C76 10 88 13 88 25V44H77V28C77 21 69 22 69 29V44H58Z"/></g><g transform="translate(96 0) skewX(-12)"><path d="M5 7L16 4V15H24V23H16V33Q16 38 23 35V43Q5 48 5 34V23H1V15H5Z"/><path fill-rule="evenodd" d="M40 14A16 15.5 0 1 1 39.99 14M40 23A5.5 6.5 0 1 0 40.01 23"/><path d="M58 15H69V19C76 10 88 13 88 25V44H77V28C77 21 69 22 69 29V44H58Z"/></g></svg>`))

func (s screen) drop(label, name string) {
	b := ui.Row(s.c.Key(name)).Height(40).AlignItems(ui.Center).Padding(0, 16).Radius(16).Background(s.soft).Gap(12).Cursor(ui.CursorPointer).Label(name).Focusable()
	r := b.Bounds()
	b.OnClick(func() { s.popup(name, "", r.X+r.W-268, r.Y+r.H+4) })
	b.Children(func() { s.txt(label, 14); ui.Icon(s.c, icons["Next"]).Size(14, 14).TextColor(s.mut).Rotate(90) })
}

// Keep the column count stable as both rails animate. Only resizing the
// actual window changes the number of tiles in a row.
func (s screen) columns() int { w, _ := s.c.Size(); return max(2, min(7, int((w-100)/254))) }
