package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/json"
	"fmt"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed fonts/*.ttf
var fonts embed.FS

func register() {
	for n, f := range map[string]string{"Onest": "Onest-Regular", "Bold": "Onest-Bold", "Poster": "Anton"} {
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
	Roots, Files, Saved, Recent, Names []string
	Lists                              map[string][]string
	Pos                                map[string]float64
	When                               map[string]int64
	Light, Wide                        bool
	ThemeMode                          string
	PlaybackBackend                    string
	HardwareDecode                     string
	SubStyle                           subtitleAppearance
	Zoom                               float32
	ReducedMotion                      bool
	Volume, Rate                       float64
}
type app struct {
	recoveryState
	filter, retry, temp, pending  string
	trackCancel                   context.CancelFunc
	watchCancel                   context.CancelFunc
	watchPending                  bool
	trackID                       uint64
	audioPath, subtitlePath       string
	cues                          []subtitleCue
	subtitleIndex                 *subtitleTimeline
	pausedOnLoad                  bool
	subtitleDelay, audioDelay     time.Duration
	pendingSidecar, backendNotice string
	hud                           playerHUD
	cancel                        context.CancelFunc
	state
	dir, page, query, notice, chosen, menu, subject, draft, collection, folder, series, now string
	items                                                                                   map[string]film
	paths, queue                                                                            []string
	images                                                                                  map[string]ui.ImageSource
	win                                                                                     *mygo.Window
	p                                                                                       playbackPlayer
	seek                                                                                    float64
	last, motion                                                                            time.Time
	show, opened, scan, rescan, full, loaded                                                bool
	x, y, mx, my                                                                            float32
	offset, limit, lead                                                                     int
}

func newApp(dir string) *app {
	a := &app{dir: dir, page: "Home", items: map[string]film{}, images: map[string]ui.ImageSource{}, state: state{Volume: .75, Rate: 1, Lists: map[string][]string{}, Pos: map[string]float64{}, When: map[string]int64{}}}
	if dir != "" {
		b, e := os.ReadFile(filepath.Join(dir, "library.json"))
		if e == nil && json.Unmarshal(b, &a.state) != nil {
			panic("Cannot read library.json. Original file retained.")
		}
	}
	if a.ThemeMode != "System" && a.ThemeMode != "Light" && a.ThemeMode != "Dark" {
		a.ThemeMode = "Dark"
		if a.Light {
			a.ThemeMode = "Light"
		}
	}
	if a.Zoom != 0 && (a.Zoom < .75 || a.Zoom > 2) {
		a.Zoom = 0
	}
	if a.HardwareDecode != "Off" {
		a.HardwareDecode = "Auto"
	}
	if a.PlaybackBackend != "Advanced" {
		a.PlaybackBackend = "System"
	}
	a.SubStyle = normalizedSubtitleAppearance(a.SubStyle)
	a.loadIndex()
	if len(a.Names) > 0 {
		a.collection = a.Names[0]
	}
	return a
}
func (a *app) save() {
	if a.dir == "" {
		return
	}
	b, e := json.Marshal(a.state)
	if e == nil {
		path := filepath.Join(a.dir, "library.json")
		e = os.WriteFile(path+".tmp", b, 0600)
		if e == nil {
			e = os.Rename(path+".tmp", path)
		}
	}
	if e != nil {
		a.notice = e.Error()
	}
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
	for _, f := range os.Args[1:] {
		k, _ := filepath.Abs(f)
		if info, e := os.Stat(k); e == nil {
			if info.IsDir() {
				a.Roots = add(a.Roots, k)
			} else {
				a.Files = add(a.Files, k)
			}
		}
	}
	mygo.App.WhenReady(func() {
		a.win = mygo.NewWindow(mygo.WindowOptions{Title: "tonton", Width: 1340, Height: 860, MinWidth: 780, MinHeight: 560, Content: ui.View(a.view)})
		a.win.OnLeaveFullScreen(func() { a.full = false })
		a.theme()
		mygo.Theme.OnUpdated(func() {
			if a.ThemeMode == "System" && a.Light == mygo.Theme.IsDark() {
				a.theme()
				a.win.Invalidate()
			}
		})
		a.watchLibrary()
		a.refresh()
	})
	if e := mygo.App.Run(); e != nil {
		panic(e)
	}
	a.shutdownCompatibility()
	if a.watchCancel != nil {
		a.watchCancel()
		a.watchCancel = nil
	}
	a.watchPending = false
	a.stop()
	a.save()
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
	if e := mygo.Theme.SetGTKCSS(fmt.Sprintf("headerbar.titlebar, window > .titlebar, headerbar.titlebar:backdrop, window > .titlebar:backdrop {background-image:none;background-color:%s;color:%s;border:none;border-bottom-width:0;box-shadow:none;outline:none;} .titlebar label, .titlebar button {color:%s;text-shadow:none;}", b, f, f)); e != nil {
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
	paths, e := mygo.Dialog.Open(mygo.OpenDialogOptions{Directory: dir, Title: "Add videos"})
	if e != nil {
		a.notice = e.Error()
		return
	}
	for _, k := range paths {
		if dir {
			a.Roots = add(a.Roots, k)
		} else {
			a.Files = add(a.Files, k)
		}
	}
	if len(paths) > 0 {
		a.save()
		a.watchLibrary()
		a.refresh()
	}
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
func run(tool string, args ...string) []byte {
	ctx, cancel := context.WithTimeout(context.Background(), 14*time.Second)
	defer cancel()
	b, _ := exec.CommandContext(ctx, tool, args...).Output()
	return b
}
func inspect(k, dir string, info os.FileInfo) film {
	f := identify(k)
	f.Stamp = info.ModTime().UnixNano()
	stem := filepath.Join(dir, "art", fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprint(k, f.Stamp, info.Size())))))
	b, e := os.ReadFile(stem + ".txt")
	if e != nil {
		b = run("ffprobe", "-v", "error", "-protocol_whitelist", "file", "-show_entries", "format=duration", "-of", "csv=p=0", k)
		if len(b) > 0 {
			os.WriteFile(stem+".txt", b, 0600)
		}
	}
	f.Seconds, _ = strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
	for _, x := range []string{strings.TrimSuffix(k, filepath.Ext(k)) + ".jpg", strings.TrimSuffix(k, filepath.Ext(k)) + ".png", stem + ".jpg"} {
		if i, e := os.Stat(x); e == nil && i.Size() > 0 && i.Size() < 16<<20 {
			f.Art = x
			return f
		}
	}
	b = run("ffmpeg", "-nostdin", "-v", "error", "-protocol_whitelist", "file", "-ss", fmt.Sprintf("%.3f", f.Seconds*.22), "-i", k, "-frames:v", "1", "-vf", "scale=1120:-2", "-q:v", "3", "-f", "image2pipe", "-vcodec", "mjpeg", "pipe:1")
	if len(b) > 0 && os.WriteFile(stem+".jpg", b, 0600) == nil {
		f.Art = stem + ".jpg"
	}
	return f
}
func (a *app) refresh() {
	if a.scan {
		a.rescan = true
		return
	}
	a.scan = true
	roots, files, d := slices.Clone(a.Roots), slices.Clone(a.Files), a.dir
	previous := slices.Clone(a.paths)
	go func() {
		seen := map[string]bool{}
		var found []string
		type scanJob struct {
			path string
			info os.FileInfo
		}
		jobs := make(chan scanJob, 8)
		var workers sync.WaitGroup
		for range 2 {
			workers.Add(1)
			go func() {
				defer workers.Done()
				for job := range jobs {
					f := inspect(job.path, d, job.info)
					mygo.RunOnMain(func() {
						if _, ok := a.items[job.path]; !ok {
							a.paths = append(a.paths, job.path)
						}
						a.items[job.path] = f
						delete(a.images, job.path)
						if a.win != nil {
							a.win.Invalidate()
						}
					})
				}
			}()
		}
		visit := func(k string, i os.FileInfo, e error) error {
			if e != nil || !i.Mode().IsRegular() || seen[k] || !slices.Contains([]string{".mp4", ".mkv", ".webm", ".avi", ".mov", ".m4v", ".ts", ".ogv", ".mpg"}, strings.ToLower(filepath.Ext(k))) {
				return nil
			}
			seen[k] = true
			found = append(found, k)
			jobs <- scanJob{k, i}
			return nil
		}
		for _, root := range append(files, roots...) {
			if _, err := os.Stat(root); err != nil {
				// An unplugged drive or temporarily unavailable folder should
				// not erase its entries from the current library view.
				for _, path := range previous {
					rel, err := filepath.Rel(root, path)
					if (path == root || err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) && !seen[path] {
						seen[path] = true
						found = append(found, path)
					}
				}
				continue
			}
			filepath.Walk(root, visit)
		}
		close(jobs)
		workers.Wait()
		mygo.RunOnMain(func() {
			a.scan = false
			if a.rescan {
				a.rescan = false
				a.refresh()
			}
			a.paths = found
			for k := range a.items {
				if !seen[k] {
					delete(a.items, k)
					delete(a.images, k)
				}
			}
			slices.SortStableFunc(a.paths, func(x, y string) int { return cmpStamp(a.items[x], a.items[y]) })
			if err := a.saveIndex(); err != nil {
				fmt.Fprintln(os.Stderr, "tonton: save index:", err)
			}
			if a.win != nil {
				a.win.Invalidate()
			}
		})
	}()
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
func (a *app) art(k string) ui.ImageSource {
	if src, ok := a.images[k]; ok {
		return src
	}
	if len(a.images) > 60 {
		clear(a.images)
	}
	b, e := os.ReadFile(a.items[k].Art)
	var src ui.ImageSource
	if e == nil {
		if cfg, _, e := image.DecodeConfig(bytes.NewReader(b)); e == nil && int64(cfg.Width)*int64(cfg.Height) < 16000000 {
			src, _ = ui.DecodeImage(b)
		}
	}
	a.images[k] = src
	return src
}
func (a *app) play(k string) { a.openVideo(k, k) }
func (a *app) openVideo(k, path string) {
	if a.cancel != nil {
		return
	}
	a.retry = ""
	a.stop()
	a.notice = ""
	var e error
	if strings.HasPrefix(k, "https://") || strings.HasPrefix(k, "http://") {
		u, err := url.Parse(k)
		if err != nil || u.Hostname() == "" || u.User != nil {
			a.notice = "Enter an HTTP or HTTPS video URL"
			return
		}
		a.p, e = openPlayback(k, true, a.PlaybackBackend, a.HardwareDecode)
		k = ""
		a.items[""] = film{Name: u.Hostname()}
	} else {
		a.p, e = openPlayback(path, false, a.PlaybackBackend, a.HardwareDecode)
	}
	if e != nil {
		a.failed(k, e)
		return
	}
	a.now = k
	a.loaded = false
	a.motion = time.Now()
	a.last = a.motion
	a.seek = 0
	a.p.SetVolume(a.Volume)
	a.p.Play()
	if k != "" && path == k {
		if a.advanced() != nil {
			a.pendingSidecar = k
		} else {
			a.loadSidecar(k)
		}
	}
	if k == "" {
		return
	}
	a.Recent = append([]string{k}, remove(a.Recent, k)...)
	a.When[k] = time.Now().Unix()
	a.save()
}
func (a *app) stop() {
	a.hud = playerHUD{}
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
		a.Pos[a.now] = a.p.Position().Seconds()
		if a.p.Ended() {
			a.Pos[a.now] = 0
		}
	}
	a.p.Close()
	a.releaseMediaTemp()
	a.p = nil
	a.save()
	if a.watchPending {
		a.watchPending = false
		if a.win != nil {
			a.refresh()
		}
	}
}
