package app

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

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
