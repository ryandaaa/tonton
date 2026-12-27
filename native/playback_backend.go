package main

import (
	"errors"
	"os"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"
)

// Keep system decoding available while the advanced native backend is
// evaluated. The app owns controls and layout; neither backend owns UI chrome.
type playbackPlayer interface {
	Play()
	Pause()
	Playing() bool
	Ended() bool
	Ready() bool
	Size() (int, int)
	Err() error
	Duration() time.Duration
	Position() time.Duration
	Seek(time.Duration)
	SetRate(float64)
	SetVolume(float64)
	Close()
	Surface(*ui.Context, float32, float32) ui.Element
}

type systemPlayer struct{ *ui.VideoPlayer }

func (p *systemPlayer) SetRate(v float64)   { p.VideoPlayer.SetRate(v) }
func (p *systemPlayer) SetVolume(v float64) { p.VideoPlayer.SetVolume(v) }
func (p *systemPlayer) Surface(c *ui.Context, w, h float32) ui.Element {
	return ui.Video(c, p.VideoPlayer).Absolute().Left(0).Top(0).Size(w, h).Fit(ui.Contain)
}

type mediaTrack struct {
	// Opaque external-file identity used only to reject/remap stale native
	// track IDs after a reload; never use source paths as UI labels.
	SourceKey                    [16]byte
	ID                           int64
	Kind, Title, Language, Codec string
	Layout                       string
	Channels                     int
	Selected, External, Forced   bool
}

type advancedControls interface {
	Tracks() []mediaTrack
	SelectTrack(string, int64) bool
	AddExternalAudio(string) bool
	AddExternalSubtitle(string) bool
	OriginalAudio() bool
	AudioDelay(float64) bool
	SubtitleDelay(float64) bool
	SubtitleAppearance(subtitleAppearance) bool
	LastNotice() string
}
type playbackDiagnostics struct {
	Engine, Renderer, Hardware          string
	DecodedDrops, OutputDrops           int64
	Rendered, UIReplaced, HiddenSkipped uint64
	UIConsumed                          uint64
	SurfaceWidth, SurfaceHeight         int
}
type diagnosticPlayer interface{ Diagnostics() playbackDiagnostics }

// Backends with asynchronously owned native teardown expose completion.
// A temporary conversion must stay leased until the decoder releases it.
type asynchronousClosePlayer interface{ ClosedDone() <-chan struct{} }

// Native minimize/hide events, not guessed redraw cadence, determine whether
// an expensive video surface is actually offscreen.
type surfaceVisibilityPlayer interface{ SetSurfaceHidden(bool) }

// A native frame arrives asynchronously. On actual windows, request a
// coalesced redraw only when pixels change instead of polling at 60Hz.
type frameNoticePlayer interface{ SetFrameNotifier(func()) }

// Optional real cache state, never inferred from a slow frame or unchanged
// position. Negative percent means that the native backend has no estimate.
type bufferingPlayer interface{ Buffering() (bool, int) }

// Called by the UI owner after closing the old decoder. The displayed
// element may still retain its own ImageSource for the current paint, but
// the retired player no longer needs to retain a second bitmap reference.
type retiredSurfacePlayer interface{ RetireSurface() }

func (a *app) setSurfaceHidden(hidden bool) {
	if p, ok := a.p.(surfaceVisibilityPlayer); ok {
		p.SetSurfaceHidden(hidden)
	}
}
func (a *app) syncSurfaceVisibility() {
	if a.win == nil {
		return
	}
	hidden := a.win.IsMinimized() || !a.win.IsVisible()
	a.setSurfaceHidden(hidden)
	if !hidden {
		a.win.Invalidate()
	}
}

type subtitleAppearance struct {
	Size, Position              int
	Color, Background, Encoding string
	OverrideASS                 bool
}

var errAdvancedUnavailable = errors.New("advanced playback engine unavailable")

// The opt-in backend is explicitly experimental until its performance and
// physical GPU/audio gates have been completed. Tests may force either backend.
func openPlayback(path string, remote bool, preference string, hardware string) (playbackPlayer, error) {
	forced := os.Getenv("TONTON_BACKEND")
	if forced != "" {
		preference = forced
	}
	if preference == "Advanced" || preference == "mpv" {
		return openAdvancedPlayback(path, remote, hardware)
	}
	var p *ui.VideoPlayer
	var err error
	if remote {
		p, err = video.OpenURL(path)
	} else {
		p, err = video.Open(path)
	}
	if err != nil {
		return nil, err
	}
	return &systemPlayer{p}, nil
}
