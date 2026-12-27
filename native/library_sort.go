package main

import (
	"cmp"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var librarySortOptions = []string{"Recently added", "Title A–Z", "Title Z–A", "Shortest", "Longest"}
var seasonFolder = regexp.MustCompile(`(?i)^(?:season[ _.-]*[0-9]{1,3}|s[0-9]{1,3})$`)

// Same named series in unrelated directories are independent. Conventional
// Season 1/Season 2 subfolders share their parent show's identity.
func seriesDirectory(path string) string {
	dir := filepath.Dir(path)
	if seasonFolder.MatchString(filepath.Base(dir)) {
		dir = filepath.Dir(dir)
	}
	return dir
}
func seriesIdentity(path, name string) string {
	return pathMapKey(seriesDirectory(path)) + "\x00" + strings.ToLower(strings.TrimSpace(name))
}
func libraryMatch(key string, f film, tokens []string) bool {
	if len(tokens) == 0 {
		return true
	}
	haystack := strings.ToLower(f.Name + " " + f.Ep + " " + key)
	for _, tok := range tokens {
		if !strings.Contains(haystack, tok) {
			return false
		}
	}
	return true
}
func (a *app) sortLibraryIDs(ids []string, mode string, folders bool) {
	if len(ids) < 2 {
		return
	}
	type row struct {
		key, title, path string
		duration         float64
		stamp            int64
	}
	rows := make([]row, len(ids))
	for i, k := range ids {
		f := a.items[k]
		title := f.Name
		if folders {
			title = filepath.Base(filepath.Dir(k))
		}
		rows[i] = row{key: k, title: strings.ToLower(title), path: strings.ToLower(k), duration: f.Seconds, stamp: f.Stamp}
	}
	slices.SortStableFunc(rows, func(x, y row) int {
		var order int
		switch mode {
		case "Title A–Z":
			order = cmp.Compare(x.title, y.title)
		case "Title Z–A":
			order = cmp.Compare(y.title, x.title)
		case "Shortest", "Longest":
			if x.duration <= 0 && y.duration > 0 {
				return 1
			}
			if y.duration <= 0 && x.duration > 0 {
				return -1
			}
			if mode == "Shortest" {
				order = cmp.Compare(x.duration, y.duration)
			} else {
				order = cmp.Compare(y.duration, x.duration)
			}
		case "Recently added":
			order = cmp.Compare(y.stamp, x.stamp)
		default:
			order = cmp.Compare(x.path, y.path)
		}
		if order == 0 {
			order = cmp.Compare(x.title, y.title)
		}
		if order == 0 {
			order = cmp.Compare(x.path, y.path)
		}
		return order
	})
	for i, row := range rows {
		ids[i] = row.key
	}
}

type seriesCardStat struct {
	count        int
	name, folder string
	duplicate    bool
}
type seriesCardIndex struct {
	revision uint64
	count    int
	groups   map[string]seriesCardStat
}

func (a *app) seriesCardInfo(key string) seriesCardStat {
	index := a.libraryView.seriesCards
	if index == nil || index.revision != a.libraryScan.revision || index.count != len(a.paths) || a.dir == "" {
		index = &seriesCardIndex{revision: a.libraryScan.revision, count: len(a.paths), groups: map[string]seriesCardStat{}}
		names := map[string]int{}
		for _, k := range a.paths {
			f := a.items[k]
			if f.Ep == "" {
				continue
			}
			id := seriesIdentity(k, f.Name)
			stat, exists := index.groups[id]
			if !exists {
				stat.name = strings.ToLower(strings.TrimSpace(f.Name))
				stat.folder = seriesDirectory(k)
				names[stat.name]++
			}
			stat.count++
			index.groups[id] = stat
		}
		for id, stat := range index.groups {
			stat.duplicate = names[stat.name] > 1
			index.groups[id] = stat
		}
		if a.dir != "" {
			a.libraryView.seriesCards = index
		}
	}
	return index.groups[seriesIdentity(key, a.items[key].Name)]
}

// Episode rows need not repeat the show's name, season code and extension.
// The exact original filename remains available as a tooltip. Only a
// filename suffix before common release/encoding tags is treated as a title.
var episodeReleaseToken = regexp.MustCompile(`(?i)(?:^| )(?:[0-9]{3,4}p|4k|web[- ]?(?:dl|rip)|blu[- ]?ray|hdr10?|x26[45]|h26[45]|hevc|avc|aac|ddp|remux)(?: |$)`)

func episodeDisplayName(path, code string) string {
	label := fmt.Sprintf("Episode %d", epIndex(code)%1000)
	base := strings.NewReplacer(".", " ", "_", " ").Replace(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
	match := ep.FindStringIndex(base)
	if match == nil {
		return label
	}
	title := strings.Trim(base[match[1]:], " -")
	if release := episodeReleaseToken.FindStringIndex(title); release != nil {
		title = strings.Trim(title[:release[0]], " -")
	}
	if title != "" {
		label += "  " + title
	}
	return label
}
