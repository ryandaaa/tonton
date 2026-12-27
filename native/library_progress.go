package main

// Keep completed and resumable states distinct. Reaching actual decoder EOF
// is completion, not merely opening a file or moving the seek bar. A short
// accidental reopen of an already watched video does not clear completion.
func (a *app) recordPlaybackProgress(key string, seconds float64, ended bool) {
	if !statePathOK(key) {
		return
	}
	if ended {
		if a.Watched == nil {
			a.Watched = map[string]bool{}
		}
		a.Watched[key] = true
		delete(a.Pos, key)
		return
	}
	if !stateFinite(seconds) || seconds < 0 || seconds > 365*24*3600 {
		return
	}
	if a.Watched[key] {
		if seconds < 2 {
			delete(a.Pos, key)
			return
		}
		delete(a.Watched, key)
	}
	if a.Pos == nil {
		a.Pos = map[string]float64{}
	}
	a.Pos[key] = seconds
}
func (a *app) markWatched(key string, watched bool) {
	if _, ok := a.items[key]; !ok || !statePathOK(key) {
		return
	}
	if watched {
		if a.Watched == nil {
			a.Watched = map[string]bool{}
		}
		a.Watched[key] = true
	} else {
		delete(a.Watched, key)
	}
	delete(a.Pos, key)
	a.save()
}
