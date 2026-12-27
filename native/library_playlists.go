package main

import (
	"slices"
	"strings"
)

func (a *app) playlistNameAvailable(name, except string) bool {
	if !stateNameOK(name) || len([]rune(name)) > 160 || strings.TrimSpace(name) == "" {
		return false
	}
	for _, existing := range a.Names {
		if existing != except && strings.EqualFold(existing, name) {
			return false
		}
	}
	for existing := range a.Lists {
		if existing != except && strings.EqualFold(existing, name) {
			return false
		}
	}
	return true
}
func (a *app) createPlaylist(name, key string) bool {
	name = strings.TrimSpace(name)
	if len(a.Names) >= maxStatePlaylistNames || !a.playlistNameAvailable(name, "") {
		a.notice = "Choose a unique playlist name."
		return false
	}
	a.Names = append(a.Names, name)
	a.Lists[name] = nil
	if key != "" {
		a.Lists[name] = add(a.Lists[name], key)
	}
	a.collection = name
	a.offset = 0
	a.notice = ""
	a.save()
	return true
}
func (a *app) renamePlaylist(old, name string) bool {
	name = strings.TrimSpace(name)
	if !slices.Contains(a.Names, old) || !a.playlistNameAvailable(name, old) {
		a.notice = "Choose a unique playlist name."
		return false
	}
	if old == name {
		return true
	}
	// Rename metadata in place, preserving exact playlist order and media
	// paths. No local audio/video file is renamed or removed.
	a.Lists[name] = a.Lists[old]
	delete(a.Lists, old)
	for i, v := range a.Names {
		if v == old {
			a.Names[i] = name
		}
	}
	if a.collection == old {
		a.collection = name
	}
	a.notice = ""
	a.save()
	return true
}
func (a *app) deletePlaylist(name string) bool {
	if !slices.Contains(a.Names, name) {
		return false
	}
	a.Names = remove(a.Names, name)
	delete(a.Lists, name)
	if a.collection == name {
		a.collection = ""
		if len(a.Names) > 0 {
			a.collection = a.Names[0]
		}
		a.offset = 0
	}
	a.save()
	return true
}
func (a *app) movePlaylistItem(key string, delta int) {
	rows := a.Lists[a.collection]
	i := slices.Index(rows, key)
	j := i + delta
	if i < 0 || j < 0 || j >= len(rows) {
		return
	}
	rows[i], rows[j] = rows[j], rows[i]
	a.save()
}

// The page displayed by the library is at most 30 videos. Queue operations
// use the full ordered playlist, not its visible page.
func playlistQueue(ids []string, from string) []string {
	if from != "" {
		i := slices.Index(ids, from)
		if i < 0 {
			return nil
		}
		ids = ids[i:]
	}
	return slices.Clone(ids)
}
func (a *app) startOrderedQueue(ids []string, from string) bool {
	rows := playlistQueue(ids, from)
	if len(rows) == 0 {
		return false
	}
	if !a.openVideo(rows[0], rows[0]) {
		return false
	}
	a.queue = rows[1:]
	a.queueBack = slices.Clone(ids[:len(ids)-len(rows)])
	a.desktopMediaChanged()
	return true
}
func (a *app) startPlaylist(from string) bool {
	if a.page != "Playlists" || a.query != "" {
		return false
	}
	return a.startOrderedQueue(a.visibleLibraryIDs(), from)
}
func (a *app) seriesResume(ids []string) string {
	// Only use a genuine saved resume within this exact series identity.
	// Unrelated series with the same title are deliberately excluded.
	// A short history normally finds a match before doing any allocation.
	var members map[string]bool
	checked := 0
	for _, k := range a.Recent {
		if a.Pos[k] <= 0 || a.Watched[k] {
			continue
		}
		checked++
		if checked == 8 && len(ids) > 32 {
			members = make(map[string]bool, len(ids))
			for _, id := range ids {
				members[id] = true
			}
		}
		if (members != nil && members[k]) || (members == nil && slices.Contains(ids, k)) {
			return k
		}
	}
	return ""
}

// Continue a partly watched series even if its last episode reached EOF.
// A saved partial episode wins; otherwise use the first unwatched episode
// in the complete ordered series. No progress is inferred from history alone.
func (a *app) seriesContinue(ids []string) string {
	if resume := a.seriesResume(ids); resume != "" {
		return resume
	}
	firstUnwatched := ""
	anyWatched := false
	for _, id := range ids {
		if a.Watched[id] {
			anyWatched = true
		} else if firstUnwatched == "" {
			firstUnwatched = id
		}
	}
	if anyWatched {
		return firstUnwatched
	}
	return ""
}
func (a *app) startSeriesQueue(from string, resume bool) bool {
	if a.page != "Library" || a.series == "" || a.query != "" {
		return false
	}
	rows := a.visibleLibraryIDs()
	if from == "" && resume {
		from = a.seriesContinue(rows)
	}
	return a.startOrderedQueue(rows, from)
}

func (a *app) clearQueue() {
	a.queue, a.queueBack = nil, nil
	a.desktopMediaChanged()
}
func (a *app) queueNeighbor(next bool) string {
	if next && len(a.queue) > 0 {
		return a.queue[0]
	}
	if !next && len(a.queueBack) > 0 {
		return a.queueBack[len(a.queueBack)-1]
	}
	return ""
}
func (a *app) canNavigateQueue(next bool) bool {
	key := a.queueNeighbor(next)
	return a.p != nil && key != "" && !a.libraryPathUnavailable(key)
}

// Update the two halves of the ordered queue only after the candidate was
// successfully adopted. Manual next/previous preserve pause; actual EOF
// starts the next episode. A rejected or missing candidate leaves the entire
// queue and current decoder unchanged.
func (a *app) navigateQueue(next, preservePause bool) bool {
	key := a.queueNeighbor(next)
	if a.p == nil || key == "" {
		return false
	}
	current := a.now
	paused := preservePause && !a.p.Playing() && !a.p.Ended()
	if !a.openVideoChecked(key, key, nil, nil, paused) {
		return false
	}
	if next {
		if current != "" {
			a.queueBack = append(a.queueBack, current)
		}
		a.queue = a.queue[1:]
	} else {
		a.queueBack = a.queueBack[:len(a.queueBack)-1]
		if current != "" {
			a.queue = append([]string{current}, a.queue...)
		}
	}
	a.desktopMediaChanged()
	return true
}
func (a *app) advanceQueue() bool {
	return a.navigateQueue(true, false)
}
func (a *app) contextualQueue(key string) []string {
	if a.query == "" && (a.page == "Playlists" || a.page == "Library" && a.series != "") {
		rows := a.visibleLibraryIDs()
		// A detail sidebar can link to a sibling outside the open series or
		// playlist. Do not turn that explicit play into a failed queue lookup.
		if slices.Contains(rows, key) {
			return rows
		}
	}
	return nil
}
func (a *app) playFromStart(k string) bool {
	// Keep the recorded resume point if the requested source cannot open.
	var opened bool
	if rows := a.contextualQueue(k); len(rows) > 0 {
		opened = a.startOrderedQueue(rows, k)
	} else {
		opened = a.openVideo(k, k)
		if opened {
			a.clearQueue()
		}
	}
	if !opened {
		return false
	}
	a.Pos[k] = 0
	delete(a.Watched, k)
	a.save()
	return true
}

func (a *app) playVisible(k string) {
	if rows := a.contextualQueue(k); len(rows) > 0 {
		a.startOrderedQueue(rows, k)
	} else {
		a.play(k)
	}
}
