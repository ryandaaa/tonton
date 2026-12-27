package main

import (
	"github.com/egoist/mygo"
	"os"
	"path/filepath"
)

// Files explicitly opened from the file manager/argument list or dropped on
// the native window are also registered in the local collection. Folders
// are registered for indexing, never automatically played as playlists.
func (a *app) collectOpenPaths(paths []string) (videos []string, changed bool) {
	seen := map[string]bool{}
	for _, arg := range paths {
		p, e := filepath.Abs(arg)
		if e != nil {
			continue
		}
		p = filepath.Clean(p)
		info, e := os.Stat(p)
		if e != nil {
			continue
		}
		if info.IsDir() {
			before := len(a.Roots)
			a.Roots = add(a.Roots, p)
			changed = changed || len(a.Roots) != before
		} else if info.Mode().IsRegular() && videoFile(p) {
			before := len(a.Files)
			a.Files = add(a.Files, p)
			changed = changed || len(a.Files) != before
			key := pathMapKey(p)
			if !seen[key] {
				seen[key] = true
				videos = append(videos, p)
			}
		}
	}
	return videos, changed
}
func (a *app) openPathBatch(videos []string) bool {
	if len(videos) == 0 {
		return false
	}
	if !a.openVideo(videos[0], videos[0]) {
		return false
	}
	a.queue = playlistQueue(videos[1:], "")
	return true
}
func (a *app) acceptDroppedPaths(paths []string) {
	videos, changed := a.collectOpenPaths(paths)
	if !changed && len(videos) == 0 {
		a.notice = "No supported video or folder."
		return
	}
	if changed {
		a.save()
		if a.win != nil {
			a.watchLibrary()
			a.refresh()
		}
	}
	if len(videos) > 0 {
		a.openPathBatch(videos)
	}
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *app) openVideoDialog() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "Open video", Multiple: true})
	if err != nil {
		a.notice = err.Error()
		return
	}
	if len(paths) > 0 {
		a.acceptDroppedPaths(paths)
	}
}
