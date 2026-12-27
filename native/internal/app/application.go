package app

import (
	"fmt"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"os"
	"path/filepath"
	"time"
)

func Run(version string) {
	buildVersion = version
	register()
	d, e := os.UserConfigDir()
	if e != nil {
		panic(e)
	}
	d = filepath.Join(d, "tonton")
	if e = os.MkdirAll(filepath.Join(d, "art"), 0700); e != nil {
		panic(e)
	}
	a := newApp(d)
	if n := recoverTemporaryMedia(d, time.Now()); n > 0 {
		a.notice = fmt.Sprintf("Recovered %d old temporary copies.", n)
	}
	startupVideos, added := a.collectOpenPaths(os.Args[1:])
	if added {
		a.save()
	}

	mygo.App.WhenReady(func() {
		a.thumbnails.worker = newThumbnailWorker(a, nil, nil)
		a.win = mygo.NewWindow(mygo.WindowOptions{Title: "tonton", Width: 1340, Height: 860, MinWidth: 780, MinHeight: 560, BackgroundColor: "#202735", Content: ui.View(a.view)})
		a.win.OnLeaveFullScreen(func() { a.full = false; a.desktopMediaChanged() })
		a.win.OnMinimize(func() { a.setSurfaceHidden(true) })
		a.win.OnHide(func() { a.setSurfaceHidden(true) })
		a.win.OnRestore(a.syncSurfaceVisibility)
		a.win.OnShow(a.syncSurfaceVisibility)
		a.win.OnFileDrop(func(e *mygo.FileDropEvent) { a.acceptDroppedPaths(e.Paths) })
		a.theme()
		mygo.Theme.OnUpdated(func() {
			if a.ThemeMode == "System" && a.Light == mygo.Theme.IsDark() {
				a.theme()
				a.win.Invalidate()
			}
		})
		a.startDesktopMedia()
		a.watchLibrary()
		a.refresh()
		a.openPathBatch(startupVideos)
		a.startWindowSmoke()
	})
	if e := mygo.App.Run(); e != nil {
		panic(e)
	}
	a.closeDesktopMedia()
	a.finishFrameCapture()
	a.shutdownCompatibility()
	a.shutdownTrack()
	if a.watchCancel != nil {
		a.watchCancel()
		a.watchCancel = nil
	}
	a.watchPending = false
	a.closeLibraryWorker()
	a.stateShuttingDown = true
	a.stop()
	if !a.finishStateWrites() {
		fmt.Fprintln(os.Stderr, "tonton: library settings:", a.stateWarning)
	}
}
