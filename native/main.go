package main

import (
	"context"
	"embed"
	"fmt"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

//go:embed fonts/Onest-*.ttf
var fonts embed.FS

func register() {
	for n, f := range map[string]string{"Onest": "Onest-Regular", "Bold": "Onest-Bold"} {
		b, _ := fonts.ReadFile("fonts/" + f + ".ttf")
		if err := ui.RegisterFont(b, n); err != nil {
			panic(err)
		}
	}
}

type film struct {
	Name, Ep, Art string
	Seconds       float64
	Stamp         int64
}
type state struct {
	Version                            int `json:"Version,omitempty"`
	Roots, Files, Saved, Recent, Names []string
	Lists                              map[string][]string
	Pos                                map[string]float64
	When                               map[string]int64
	Watched                            map[string]bool `json:"Watched,omitempty"`
	Light, Wide                        bool
	SidebarWidth, DetailsWidth         float32
	ThemeMode                          string
	PlaybackBackend                    string
	HardwareDecode                     string
	RenderQuality                      int `json:"RenderQuality,omitempty"`
	SubStyle                           subtitleAppearance
	Zoom                               float32
	ReducedMotion                      bool
	Volume, Rate                       float64
}
type app struct {
	appStatePersistence
	recoveryState
	desktopMedia                  *desktopMedia
	filter, retry, temp, pending  string
	trackJob                      *audioPreparationJob
	frameCapture                  *frameCaptureJob
	watchCancel                   context.CancelFunc
	watchPending                  bool
	libraryScan                   libraryScanState
	libraryView                   libraryViewCache
	trackID                       uint64
	audioPath, subtitlePath       string
	activeStream, retryStream     string // session-only, never persisted
	cues                          []subtitleCue
	subtitleIndex                 *subtitleTimeline
	pausedOnLoad                  bool
	subtitleDelay, audioDelay     time.Duration
	pendingSidecar, backendNotice string
	hud                           playerHUD
	cancel                        context.CancelFunc
	state
	dir, page, query, notice, chosen, menu, subject, draft, collection, folder, series, now string
	librarySort, seriesKey                                                                  string
	items                                                                                   map[string]film
	paths, queue, queueBack                                                                 []string
	thumbnails                                                                              thumbnailCache
	win                                                                                     *mygo.Window
	p                                                                                       playbackPlayer
	seek                                                                                    float64
	last, motion                                                                            time.Time
	lastAudibleVolume                                                                       float64
	show, opened, scan, rescan, full, loaded                                                bool
	sidebarDrag, detailsDrag                                                                bool
	x, y, mx, my                                                                            float32
	offset, limit, lead                                                                     int
}

func newApp(dir string) *app {
	a := &app{dir: dir, page: "Home", items: map[string]film{}}
	a.loadPersistentState()
	a.loadIndex()
	if len(a.Names) > 0 {
		a.collection = a.Names[0]
	}
	return a
}
func main() {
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
func (a *app) theme() {
	if a.win == nil {
		return
	}
	t, b, f := mygo.ThemeDark, "#202735", "#f1f4fa"
	if a.Light {
		t, b, f = mygo.ThemeLight, "#e1eaf5", "#19202b"
	}
	if a.ThemeMode == "System" {
		t = mygo.ThemeSystem
		if mygo.Theme.Source() != t {
			mygo.Theme.SetSource(t)
		}
		a.Light = mygo.Theme.IsDark() == false
		b, f = "#202735", "#f1f4fa"
		if a.Light {
			b, f = "#e1eaf5", "#19202b"
		}
	}
	if mygo.Theme.Source() != t {
		mygo.Theme.SetSource(t)
	}
	a.win.SetWindowButtonsTheme(t)
	a.win.SetBackgroundColor(b)
	// The native GTK surface, not just the title bar, needs an opaque
	// background during partial repaint, resize and compositor damage.
	if e := mygo.Theme.SetGTKCSS(fmt.Sprintf("window.background {background-image:none;background-color:%s;} headerbar.titlebar, window > .titlebar, headerbar.titlebar:backdrop, window > .titlebar:backdrop {background-image:none;background-color:%s;color:%s;border:none;border-bottom-width:0;box-shadow:none;outline:none;} .titlebar label, .titlebar button {color:%s;text-shadow:none;}", b, b, f, f)); e != nil {
		fmt.Fprintln(os.Stderr, e)
	}
}
func add(v []string, k string) []string {
	if !slices.Contains(v, k) {
		return append(v, k)
	}
	return v
}
func remove(v []string, k string) []string {
	return slices.DeleteFunc(v, func(x string) bool { return k == x })
}
func toggle(v []string, k string) []string {
	if slices.Contains(v, k) {
		return remove(v, k)
	}
	return append(v, k)
}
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

var ep = regexp.MustCompile("(?i)\\bS[0-9]{1,2}E[0-9]{1,3}\\b")

func identify(k string) film {
	base := strings.TrimSuffix(filepath.Base(k), filepath.Ext(k))
	name := strings.NewReplacer(".", " ", "_", " ").Replace(base)
	f := film{Name: name}
	if x := ep.FindString(name); x != "" {
		f.Ep = strings.ToUpper(x)
		f.Name = strings.Trim(strings.Split(name, x)[0], " -")
		if f.Name == "" {
			f.Name = filepath.Base(filepath.Dir(k))
		}
	}
	return f
}
func cmpStamp(x, y film) int {
	if x.Stamp > y.Stamp {
		return -1
	}
	if x.Stamp < y.Stamp {
		return 1
	}
	return 0
}
func (a *app) play(k string) {
	if a.openVideo(k, k) {
		a.clearQueue()
	}
}
func (a *app) openVideo(k, path string) bool {
	return a.openVideoChecked(k, path, nil, nil, false)
}
func (a *app) openVideoChecked(k, path string, verify func() error, reject func(playbackPlayer), startPaused bool) bool {
	if a.cancel != nil {
		return false
	}
	// Refuse a stale/unmounted source or malformed URL before touching an
	// existing player. Runtime errors still flow through the recovery UI.
	if err := a.validateLibraryPlaybackPath(k); err != nil {
		a.notice = err.Error()
		return false
	}
	remote := strings.HasPrefix(k, "https://") || strings.HasPrefix(k, "http://")
	var hostname string
	var source *mediaSourceIdentity
	if remote {
		u, err := url.Parse(k)
		if err != nil || u.Hostname() == "" || u.User != nil || u.Scheme != "https" && u.Scheme != "http" {
			a.notice = "Enter an HTTP or HTTPS video URL"
			return false
		}
		hostname = u.Hostname()
	} else {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			if err == nil {
				err = fmt.Errorf("File is not a regular video")
			}
			if a.p == nil {
				a.failed(k, err)
			} else {
				a.notice, _ = playbackFailure(k, err)
			}
			return false
		}
		identity, err := captureMediaSource(k)
		if err != nil {
			a.notice = err.Error()
			return false
		}
		source = &identity
	}
	// Both engines initially hold playback until the player surface or
	// explicit Play() starts it. Keep the old player if creation fails.
	if remote {
		path = k
	}
	next, err := openPlayback(path, remote, a.PlaybackBackend, a.HardwareDecode)
	if err != nil {
		if a.p == nil {
			a.failed(k, err)
		} else {
			a.notice, _ = playbackFailure(k, err)
		}
		return false
	}
	// The original source (and a conversion lease, if provided) must
	// still be the validated files after candidate creation. Reject only
	// the candidate, leaving the existing decoder and state intact.
	var changed error
	if source != nil {
		changed = a.validateLibraryPlaybackPath(k)
		if changed == nil {
			changed = verifyMediaSources(*source)
		}
	}
	if changed == nil && verify != nil {
		changed = verify()
	}
	if changed != nil {
		next.Close()
		if reject != nil {
			reject(next)
		}
		a.notice = changed.Error()
		return false
	}
	// The new player owns its decoder now. Close the previous player only
	// after the new engine has been successfully constructed.
	a.stop()
	a.retry, a.retryStream, a.notice = "", "", ""
	a.p = next
	if p, ok := next.(videoQualityControls); ok && a.RenderQuality != videoQualityAuto {
		p.SetRenderQuality(a.RenderQuality)
	}
	if a.win != nil {
		if p, ok := next.(frameNoticePlayer); ok {
			// MyGo Window.Invalidate is asynchronous, goroutine-safe and
			// coalesces multiple requests before the next native frame.
			p.SetFrameNotifier(a.win.Invalidate)
		}
	}
	a.syncSurfaceVisibility()
	a.originalMedia = source
	if remote {
		a.activeStream = path
		k = ""
		a.items[""] = film{Name: hostname}
	} else {
		a.activeStream = ""
	}
	a.now = k
	if k != "" {
		if _, ok := a.items[k]; !ok {
			a.items[k] = identify(k)
		}
	}
	a.loaded = false
	a.motion = time.Now()
	a.last = a.motion
	a.seek = 0
	a.p.SetVolume(a.Volume)
	if startPaused {
		a.pausedOnLoad = true
		a.p.Pause()
	} else {
		a.p.Play()
	}
	if k != "" && path == k {
		if a.advanced() != nil {
			a.pendingSidecar = k
		} else {
			a.loadSidecar(k)
		}
	}
	if k != "" {
		a.Recent = append([]string{k}, remove(a.Recent, k)...)
		a.When[k] = time.Now().Unix()
		a.save()
	}
	a.desktopMediaChanged()
	return true
}
func (a *app) stop() {
	a.hud = playerHUD{}
	a.activeStream = ""
	a.cancelTrack()
	a.audioPath, a.subtitlePath = "", ""
	a.cues = nil
	a.subtitleIndex = nil
	a.subtitleDelay, a.audioDelay = 0, 0
	a.pendingSidecar, a.backendNotice = "", ""
	a.pausedOnLoad = false
	if a.p == nil {
		return
	}
	if a.loaded && a.now != "" {
		a.recordPlaybackProgress(a.now, a.p.Position().Seconds(), a.p.Ended())
	}
	a.p.Close()
	if retired, ok := a.p.(retiredSurfacePlayer); ok {
		retired.RetireSurface()
	}
	a.releaseMediaTemp(a.p)
	a.p = nil
	a.desktopMediaChanged()
	a.save()
	if a.watchPending {
		a.watchPending = false
		if a.win != nil {
			a.refreshLibrary(false)
		}
	}
}
