package app

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"tonton/internal/fileguard"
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
			key := seriesIdentity(k, f.Name)
			if seen[key] {
				continue
			}
			seen[key] = true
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
		sortLabel := s.librarySort
		if sortLabel == "" {
			sortLabel = "Recently added"
		}
		s.drop(sortLabel, "Sort")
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

// Pagination renders at most thirty entries, but previously recomputed the
// complete result set on every frame. Cache the paths-derived filter keyed
// by the immutable index revision and all query/filter controls. User
// shelves (history, saved, playlists) are evaluated directly because their
// membership changes independently of the local index.
type libraryViewKey struct {
	revision                                             uint64
	page, query, filter, series, folder, sort, seriesKey string
	limit                                                int
}
type libraryViewCache struct {
	valid       bool
	key         libraryViewKey
	ids         []string
	folderIndex *folderSiblingIndex
	seriesCards *seriesCardIndex
}

func (a *app) visibleLibraryIDs() []string {
	src := a.paths
	count := len(a.libraryScan.snapshot.Paths)
	if a.libraryScan.previewing {
		count = a.libraryScan.previewCount
	}
	cacheable := a.dir != "" && len(a.paths) == count
	if a.query == "" {
		switch a.page {
		case "My List":
			src = a.Saved
			cacheable = false
		case "History":
			src = a.Recent
			cacheable = false
		case "Playlists":
			src = a.Lists[a.collection]
			cacheable = false
		}
	}
	key := libraryViewKey{revision: a.libraryScan.revision, page: a.page, query: a.query, filter: a.filter, series: a.series, folder: a.folder, limit: a.limit, sort: a.librarySort, seriesKey: a.seriesKey}
	if cacheable && a.libraryView.valid && a.libraryView.key == key {
		return a.libraryView.ids
	}
	query := strings.ToLower(strings.TrimSpace(a.query))
	tokens := strings.Fields(query)
	ids := make([]string, 0, min(len(src), 256))
	for _, k := range src {
		f, ok := a.items[k]
		if !ok {
			continue
		}
		if query != "" {
			if !strings.Contains(strings.ToLower(k+" "+f.Name+" "+f.Ep), query) {
				continue
			}
		} else {
			if a.page == "Library" {
				if a.series != "" {
					if f.Ep == "" || (a.seriesKey == "" && f.Name != a.series) || (a.seriesKey != "" && seriesIdentity(k, f.Name) != a.seriesKey) {
						continue
					}
				} else if (a.filter != "" && a.filter != "All" && a.filter != kind(f)) || a.limit > 0 && (f.Seconds <= 0 || f.Seconds > float64(a.limit*60)) {
					continue
				}
			}
			if a.page == "Folders" && a.folder != "" && !fileguard.SamePath(filepath.Dir(k), a.folder) {
				continue
			}
		}
		ids = append(ids, k)
	}
	// Prefer exact phrase matches. Only relax to all-token search when
	// no exact title/path/episode phrase exists, avoiding noisy results
	// caused by a number repeated elsewhere in a directory path.
	if query != "" && len(ids) == 0 && len(tokens) > 1 {
		for _, k := range src {
			if f, ok := a.items[k]; ok && libraryMatch(k, f, tokens) {
				ids = append(ids, k)
			}
		}
	}
	if query != "" && a.librarySort != "" {
		a.sortLibraryIDs(ids, a.librarySort, false)
	}

	if a.page == "Library" && a.query == "" {
		if a.series == "" {
			ids = a.group(ids)
			// Sort grouped cards after choosing their representative, so
			// changing sort order does not replace an entire show's artwork.
			if a.librarySort != "" {
				a.sortLibraryIDs(ids, a.librarySort, false)
			}
		} else {
			// Normalize the episode sort value once, not repeatedly in
			// comparisons during a large-series stable sort.
			type row struct {
				key   string
				order int
			}
			rows := make([]row, len(ids))
			for i, k := range ids {
				rows[i] = row{k, epIndex(a.items[k].Ep)}
			}
			slices.SortStableFunc(rows, func(x, y row) int { return x.order - y.order })
			for i, r := range rows {
				ids[i] = r.key
			}
		}
	}
	if a.page == "Folders" && a.query == "" && a.folder != "" {
		a.sortLibraryIDs(ids, "", false)
	}

	if a.page == "Folders" && a.folder == "" && a.query == "" {
		seen := make(map[string]bool)
		groups := ids[:0]
		for _, k := range ids {
			d := pathMapKey(filepath.Dir(k))
			if !seen[d] {
				seen[d] = true
				groups = append(groups, k)
			}
		}
		ids = groups
		a.sortLibraryIDs(ids, "Title A–Z", true)
	}
	if cacheable {
		a.libraryView.valid, a.libraryView.key, a.libraryView.ids = true, key, ids
	}
	return ids
}

// Keep seven per directory: after excluding the selected item, a detail
// panel can still show up to six without walking the whole library each frame.
type folderSiblingIndex struct {
	revision uint64
	count    int
	siblings map[string][]string
}

func (a *app) folderSiblings(k string) []string {
	index := a.libraryView.folderIndex
	count := len(a.paths)
	cacheable := a.dir != ""
	if index == nil || !cacheable || index.revision != a.libraryScan.revision || index.count != count {
		index = &folderSiblingIndex{revision: a.libraryScan.revision, count: count, siblings: make(map[string][]string)}
		for _, other := range a.paths {
			folder := pathMapKey(filepath.Dir(other))
			if len(index.siblings[folder]) < 7 {
				index.siblings[folder] = append(index.siblings[folder], other)
			}
		}
		if cacheable {
			a.libraryView.folderIndex = index
		}
	}
	return index.siblings[pathMapKey(filepath.Dir(k))]
}
