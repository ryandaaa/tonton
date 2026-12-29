package app

import (
	"github.com/egoist/mygo/ui"
	"slices"
	"strconv"
	"strings"
)

func (s screen) overlay(t, w, h float32) {
	a, c, k := s.app, s.c, s.subject
	if a.opened {
		ui.Row(c).Absolute().Left(0).Top(0).Size(w, h).OnClick(func() { a.opened = false })
	}
	popupW, popupH := float32(268), float32(290)
	if a.menu == "Playback information" {
		// Diagnostic data is a list, not an action menu; show the frame
		// counters together when the available display height permits.
		popupW, popupH = 340, 460
	}
	place := anchoredPopup(w, h, a.x, a.y, popupW, popupH)
	box := ui.Column(c.Key("popup")).Absolute().Left(place.left).Width(place.width).MaxHeight(place.height).Label("Menu "+a.menu).Background(s.paper).Radius(12).Padding(8).Gap(4).Shadow(0, 5, 24, 0, ui.RGBA(0, 0, 0, .3)).Translate(0, -7*(1-t)).Opacity(t)
	if place.above {
		// Anchor the actual bottom of the box, not its maximum height.
		// Short menus sit next to the click just like long/scrollable ones.
		box.Bottom(place.inset)
	} else {
		box.Top(place.inset)
	}
	box.Children(func() {
		if a.menu == "Stream URL" || a.menu == "New playlist" {
			s.txt(a.menu, 17).Margin(6)
		}
		ui.Scroll(c.Key(a.menu)).MaxHeight(max(1, place.height-22)).Gap(1).Children(func() {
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
