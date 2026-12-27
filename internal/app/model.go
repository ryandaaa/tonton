package app

import (
	"context"
	"github.com/egoist/mygo"
	"time"
	"tonton/internal/subtitle"
)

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
	cues                          []subtitle.Cue
	subtitleIndex                 *subtitle.Timeline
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
