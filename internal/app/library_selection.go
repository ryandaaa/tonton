package app

import (
	"github.com/egoist/mygo"
)

func (a *app) choose(dir bool) {
	title := "Add videos"
	if dir {
		title = "Add folder"
	}
	paths, e := mygo.Dialog.Open(a.videoDialogOptions(title, dir))
	if e != nil {
		a.notice = e.Error()
		return
	}
	if len(paths) == 0 {
		return
	}
	valid := a.libraryDialogPaths(paths, dir)
	if len(valid) == 0 {
		a.notice = "No supported video or folder."
		return
	}
	_, changed := a.collectOpenPaths(valid)
	if changed {
		a.save()
		a.watchLibrary()
	}
	a.notice = ""
	a.refresh()
}
