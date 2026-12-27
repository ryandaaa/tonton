//go:build linux && (amd64 || arm64)

package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo/ui"
)

// Binding to libmpv's documented client and software render APIs (2.x).
// A render worker owns the render context; a separate control worker owns
// commands/events. All cross-worker state consists of immutable snapshots,
// bounded queues and a latest-frame mailbox.
type mpvAPI struct {
	create         func() uintptr
	initialize     func(uintptr) int32
	terminate      func(uintptr)
	option         func(uintptr, string, string) int32
	command        func(uintptr, uint64, **byte) int32
	property       func(uintptr, string, int32, unsafe.Pointer) int32
	stringProperty func(uintptr, string) *byte
	free           func(unsafe.Pointer)
	errorString    func(int32) *byte
	waitEvent      func(uintptr, float64) *mpvEvent
	setWake        func(uintptr, uintptr, uintptr)
	requestLog     func(uintptr, string) int32
	renderCreate   func(*uintptr, uintptr, *mpvRenderParam) int32
	renderUpdate   func(uintptr) uint64
	render         func(uintptr, *mpvRenderParam) int32
	renderWake     func(uintptr, uintptr, uintptr)
	renderFree     func(uintptr)
	apiVersion     func() uint64
}
type mpvEvent struct {
	id, errorCode int32
	reply         uint64
	data          unsafe.Pointer
}
type mpvEnd struct{ reason, errorCode int32 }
type mpvRenderParam struct {
	kind int32
	_    int32
	data unsafe.Pointer
}

const (
	mpvNone            = 0
	mpvShutdown        = 1
	mpvCommandReply    = 5
	mpvEndFile         = 7
	mpvFileLoaded      = 8
	mpvPlaybackRestart = 21
	mpvFormatFlag      = 3
	mpvFormatInt       = 4
	mpvFormatDouble    = 5
	mpvRenderAPI       = 1
	mpvRenderBlock     = 12
	mpvRenderSize      = 17
	mpvRenderFormat    = 18
	mpvRenderStride    = 19
	mpvRenderPointer   = 20
)

var mpvLoader struct {
	once sync.Once
	api  *mpvAPI
	err  error
}

func loadMPV() (*mpvAPI, error) {
	mpvLoader.once.Do(func() {
		lib, err := purego.Dlopen("libmpv.so.2", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			mpvLoader.err = fmt.Errorf("%w: install libmpv2", errAdvancedUnavailable)
			return
		}
		a := &mpvAPI{}
		bindings := []struct {
			name string
			to   any
		}{
			{"mpv_create", &a.create}, {"mpv_initialize", &a.initialize}, {"mpv_terminate_destroy", &a.terminate},
			{"mpv_set_option_string", &a.option}, {"mpv_command_async", &a.command}, {"mpv_get_property", &a.property},
			{"mpv_get_property_string", &a.stringProperty}, {"mpv_free", &a.free}, {"mpv_error_string", &a.errorString},
			{"mpv_wait_event", &a.waitEvent}, {"mpv_set_wakeup_callback", &a.setWake}, {"mpv_request_log_messages", &a.requestLog},
			{"mpv_render_context_create", &a.renderCreate}, {"mpv_render_context_update", &a.renderUpdate},
			{"mpv_render_context_render", &a.render}, {"mpv_render_context_set_update_callback", &a.renderWake},
			{"mpv_render_context_free", &a.renderFree}, {"mpv_client_api_version", &a.apiVersion},
		}
		for _, b := range bindings {
			fn, e := purego.Dlsym(lib, b.name)
			if e != nil {
				mpvLoader.err = fmt.Errorf("%w: incompatible libmpv", errAdvancedUnavailable)
				_ = purego.Dlclose(lib)
				return
			}
			purego.RegisterFunc(b.to, fn)
		}
		if a.apiVersion()>>16 != 2 {
			mpvLoader.err = fmt.Errorf("%w: unsupported libmpv ABI", errAdvancedUnavailable)
			_ = purego.Dlclose(lib)
			return
		}
		// Hold the library loaded for this process to keep native trampolines
		// valid; individual players still free all handles and contexts.
		mpvLoader.api = a
	})
	return mpvLoader.api, mpvLoader.err
}
func advancedPlaybackAvailable() bool { a, e := loadMPV(); return a != nil && e == nil }

func mpvCString(p *byte, maxLen int) string {
	if p == nil {
		return ""
	}
	b := make([]byte, 0, min(maxLen, 128))
	for i := 0; i < maxLen; i++ {
		v := *(*byte)(unsafe.Add(unsafe.Pointer(p), i))
		if v == 0 {
			break
		}
		b = append(b, v)
	}
	return strings.ToValidUTF8(string(b), "")
}
func mpvLabel(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.TrimSpace(s))
	r := []rune(s)
	if len(r) > 120 {
		r = r[:120]
	}
	return string(r)
}
func (a *mpvAPI) err(code int32) error {
	if code >= 0 {
		return nil
	}
	return fmt.Errorf("mpv: %s (%d)", mpvLabel(mpvCString(a.errorString(code), 256)), code)
}
func (a *mpvAPI) num(h uintptr, name string) float64 {
	var v float64
	if a.property(h, name, mpvFormatDouble, unsafe.Pointer(&v)) < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}
func (a *mpvAPI) integer(h uintptr, name string) int64 {
	var v int64
	if a.property(h, name, mpvFormatInt, unsafe.Pointer(&v)) < 0 {
		return 0
	}
	return v
}
func (a *mpvAPI) optionalCounter(h uintptr, name string) int64 {
	var v int64
	if a.property(h, name, mpvFormatInt, unsafe.Pointer(&v)) < 0 || v < 0 {
		return -1
	}
	return v
}
func (a *mpvAPI) flag(h uintptr, name string) bool {
	var v int32
	return a.property(h, name, mpvFormatFlag, unsafe.Pointer(&v)) >= 0 && v != 0
}
func (a *mpvAPI) str(h uintptr, name string) string {
	p := a.stringProperty(h, name)
	if p == nil {
		return ""
	}
	defer a.free(unsafe.Pointer(p))
	return mpvCString(p, 4096)
}
func (a *mpvAPI) enqueue(h uintptr, reply uint64, args []string) error {
	if len(args) == 0 || len(args) > 32 {
		return errors.New("invalid playback command")
	}
	storage := make([][]byte, len(args))
	argv := make([]*byte, len(args)+1)
	for i, arg := range args {
		if len(arg) > 16384 || strings.ContainsRune(arg, 0) {
			return errors.New("invalid playback argument")
		}
		storage[i] = append([]byte(arg), 0)
		argv[i] = &storage[i][0]
	}
	code := a.command(h, reply, &argv[0])
	runtime.KeepAlive(storage)
	runtime.KeepAlive(argv)
	return a.err(code)
}

// Native callback wakes are nonblocking and use integer handles, never Go
// pointers as native user data. One permanent trampoline serves every player.
var mpvWakeRegistry sync.Map
var mpvWakeID atomic.Uint64
var mpvWakeOnce sync.Once
var mpvWakeCallback uintptr

func mpvRegisterWake(ch chan struct{}) (uintptr, uintptr) {
	mpvWakeOnce.Do(func() {
		mpvWakeCallback = purego.NewCallback(func(token uintptr) {
			if v, ok := mpvWakeRegistry.Load(token); ok {
				select {
				case v.(chan struct{}) <- struct{}{}:
				default:
				}
			}
		})
	})
	id := uintptr(mpvWakeID.Add(1))
	mpvWakeRegistry.Store(id, ch)
	return mpvWakeCallback, id
}

type mpvSnapshot struct {
	videoView                                                     videoViewState
	sourceRotation                                                int
	audioOutput                                                   audioOutputSnapshot
	pos, dur                                                      time.Duration
	width, height                                                 int
	ready, ended, cachePaused                                     bool
	cachePercent                                                  int
	pendingTrackMutations                                         int
	err, notice                                                   string
	tracks                                                        []mediaTrack
	chapters                                                      []playbackChapter
	loopRange                                                     playbackLoop
	audioDelay, subtitleDelay, subtitleFontSize, subtitlePosition float64
	subtitleEncoding, subtitleOverride, hwdecCurrent              string
	// Populated only by opt-in synthetic subtitle decoding tests.
	testSubtitleText          string
	decoderDrops, outputDrops int64
}
type mpvAction struct {
	coalesce, description string
	args                  []string
	track                 *mediaTrack
}

// libmpv's asynchronous add/reload operations can resolve in a different
// order from their submission, including reselecting an older subtitle after
// a newer external subtitle was already attached. Track mutations therefore
// share one bounded, reply-ordered lane; ordinary transport stays responsive.
func serialTrackAction(action mpvAction) bool {
	if len(action.args) == 0 {
		return false
	}
	switch action.args[0] {
	case "audio-add", "audio-remove", "audio-reload", "sub-add", "sub-remove", "sub-reload":
		return true
	case "set":
		if len(action.args) < 2 {
			return false
		}
		switch action.args[1] {
		case "aid", "sid", "sub-codepage":
			return true
		}
	}
	return false
}

type mpvPlayer struct {
	api                                                            *mpvAPI
	handle, renderer                                               uintptr
	stop, done, renderDone, commandWake, renderSignal, eventSignal chan struct{}
	closeOnce                                                      sync.Once
	closing, wantedPause, frameReady                               atomic.Bool
	wantedSubtitleEncoding                                         atomic.Pointer[string]
	target                                                         atomic.Uint64
	renderedTarget                                                 atomic.Uint64
	quality                                                        atomic.Int32
	snapshot                                                       atomic.Pointer[mpvSnapshot]
	actionMu                                                       sync.Mutex
	actions                                                        []mpvAction
	frameMu                                                        sync.Mutex
	latest, displayed                                              *image.RGBA
	freeFrames                                                     []*image.RGBA
	freeFrameBytes                                                 int64
	bitmap                                                         *ui.Bitmap // main/UI thread only
	frameCount                                                     atomic.Uint64
	originalAudio                                                  atomic.Int64
	uiReplaced                                                     atomic.Uint64
	uiConsumed                                                     atomic.Uint64
	rendererDescription                                            string
	rendererKind                                                   string
	renderFailure                                                  atomic.Pointer[string]
	frameNotifier                                                  atomic.Pointer[func()]
	surfaceHidden                                                  atomic.Bool
	staleSurface                                                   atomic.Bool
	hiddenSkipped                                                  atomic.Uint64
	redrawWanted, redrawDone                                       atomic.Uint64
}

func openAdvancedPlayback(path string, remote bool, hardware string) (playbackPlayer, error) {
	return openAdvancedPlaybackDriver(path, remote, hardware, "")
}

// A fixed AO permits an isolated virtual PCM test to verify the server's
// default device without depending on libmpv's automatic driver order.
// Normal production playback leaves the driver empty.
func openAdvancedPlaybackDriver(path string, remote bool, hardware, testDriver string) (playbackPlayer, error) {
	a, err := loadMPV()
	if err != nil {
		return nil, err
	}
	if !remote {
		abs, e := filepath.Abs(path)
		if e != nil {
			return nil, e
		}
		st, e := os.Stat(abs)
		if e != nil {
			return nil, e
		}
		if !st.Mode().IsRegular() {
			return nil, errors.New("video is not a regular file")
		}
		path = abs
	}
	h := a.create()
	if h == 0 {
		return nil, errors.New("mpv could not create a player")
	}
	failed := true
	defer func() {
		if failed {
			a.terminate(h)
		}
	}()
	hwdec := "auto-copy"
	if hardware == "Off" || os.Getenv("TONTON_MPV_NULL_AUDIO") == "1" {
		hwdec = "no"
	}
	options := [][2]string{{"config", "no"}, {"profile", "fast"}, {"video-rotate", "no"}, {"load-scripts", "no"}, {"ytdl", "no"}, {"input-default-bindings", "no"}, {"input-vo-keyboard", "no"}, {"osc", "no"}, {"terminal", "no"}, {"vo", "libmpv"}, {"idle", "yes"}, {"keep-open", "no"}, {"pause", "yes"}, {"audio-display", "no"}, {"autoload-files", "no"}, {"sub-auto", "no"}, {"audio-file-auto", "no"}, {"hwdec", hwdec}, {"network-timeout", "15"}, {"load-unsafe-playlists", "no"}}
	allow := "file,crypto,data"
	if remote {
		allow = "http,https,tcp,tls,crypto,data"
	} else {
		// A local file may be a mislabeled playlist or reference movie.
		// libmpv's normal safe-playlist mode still allows HTTP/file entries.
		options = append(options, [2]string{"access-references", "no"})
	}
	options = append(options, [2]string{"demuxer-lavf-o", `protocol_whitelist="` + allow + `"`})
	// Transport streams frequently have nonzero start PTS or coarse
	// indexes; seek from an earlier demuxer point before exact decode.
	if !remote {
		switch strings.ToLower(filepath.Ext(path)) {
		case ".ts", ".m2ts", ".mts":
			options = append(options, [2]string{"hr-seek-demuxer-offset", "2"})
		}
	}
	// Null output is explicitly a test facility, never the normal setting.
	if os.Getenv("TONTON_MPV_NULL_AUDIO") == "1" {
		options = append(options, [2]string{"ao", "null"})
	} else if testDriver != "" {
		options = append(options, [2]string{"ao", testDriver})
	}
	for _, o := range options {
		if e := a.err(a.option(h, o[0], o[1])); e != nil {
			return nil, fmt.Errorf("mpv option %s: %w", o[0], e)
		}
	}
	if e := a.err(a.initialize(h)); e != nil {
		return nil, e
	}
	if level := os.Getenv("TONTON_MPV_DEBUG"); level != "" {
		_ = a.requestLog(h, level)
	}
	p := &mpvPlayer{api: a, handle: h, stop: make(chan struct{}), done: make(chan struct{}), renderDone: make(chan struct{}), commandWake: make(chan struct{}, 1), renderSignal: make(chan struct{}, 1), eventSignal: make(chan struct{}, 1)}
	p.target.Store(uint64(640)<<32 | 360)
	p.wantedPause.Store(true)
	p.snapshot.Store(&mpvSnapshot{})
	mode := os.Getenv("TONTON_MPV_RENDERER")
	if mode != "gl" && mode != "sw" {
		mode = "auto"
	}
	init := make(chan error, 1)
	go p.renderLoop(mode, init)
	if err = <-init; err != nil {
		<-p.renderDone
		return nil, err
	}
	cb, eventID := mpvRegisterWake(p.eventSignal)
	a.setWake(h, cb, eventID)
	failed = false
	go p.controlLoop(path, eventID, remote)
	return p, nil
}
func (p *mpvPlayer) state() *mpvSnapshot {
	if s := p.snapshot.Load(); s != nil {
		return s
	}
	return &mpvSnapshot{}
}
func (p *mpvPlayer) queueAction(action mpvAction) bool {
	if p.closing.Load() {
		return false
	}
	p.actionMu.Lock()
	defer p.actionMu.Unlock()
	if p.closing.Load() {
		return false
	}
	if action.coalesce != "" && !serialTrackAction(action) {
		// Replace older pending transport requests; append to preserve order
		// relative to independent track changes.
		for i := len(p.actions) - 1; i >= 0; i-- {
			if p.actions[i].coalesce == action.coalesce {
				p.actions = append(p.actions[:i], p.actions[i+1:]...)
				break
			}
		}
	}
	if len(p.actions) >= 64 {
		return false
	}
	p.actions = append(p.actions, action)
	select {
	case p.commandWake <- struct{}{}:
	default:
	}
	return true
}
func (p *mpvPlayer) batch() []mpvAction {
	p.actionMu.Lock()
	defer p.actionMu.Unlock()
	v := p.actions
	p.actions = nil
	return v
}
func (p *mpvPlayer) set(name, val, description string) bool {
	return p.queueAction(mpvAction{coalesce: name, description: description, args: []string{"set", name, val}})
}
func decimal(v float64) string { return strconv.FormatFloat(v, 'f', 6, 64) }
func (p *mpvPlayer) Play() {
	if p.set("pause", "no", "Playback") {
		p.wantedPause.Store(false)
	}
}
func (p *mpvPlayer) Pause() {
	if p.set("pause", "yes", "Pause") {
		p.wantedPause.Store(true)
	}
}
func (p *mpvPlayer) Playing() bool {
	s := p.state()
	return !p.closing.Load() && !p.wantedPause.Load() && !s.ended && s.err == ""
}
func (p *mpvPlayer) Buffering() (bool, int) {
	s := p.state()
	if p.closing.Load() || p.wantedPause.Load() || !s.cachePaused {
		return false, -1
	}
	return true, s.cachePercent
}
func (p *mpvPlayer) Ready() bool {
	s := p.state()
	return s.ready && s.width > 0 && s.height > 0 && p.frameReady.Load() && !p.closing.Load()
}
func (p *mpvPlayer) Ended() bool { return p.state().ended }
func (p *mpvPlayer) Err() error {
	if e := p.state().err; e != "" {
		return errors.New(e)
	}
	return nil
}
func (p *mpvPlayer) Size() (int, int)        { s := p.state(); return s.width, s.height }
func (p *mpvPlayer) Position() time.Duration { return p.state().pos }
func (p *mpvPlayer) Duration() time.Duration { return p.state().dur }
func (p *mpvPlayer) Seek(position time.Duration) {
	v := max(position, 0)
	if d := p.Duration(); d > 0 {
		v = min(v, d)
	}
	p.queueAction(mpvAction{coalesce: "seek", description: "Seek", args: []string{"seek", decimal(v.Seconds()), "absolute+exact"}})
}
func (p *mpvPlayer) SetRate(rate float64) {
	if !math.IsNaN(rate) && !math.IsInf(rate, 0) {
		p.set("speed", decimal(max(.25, min(rate, 4))), "Speed")
	}
}
func (p *mpvPlayer) SetVolume(volume float64) {
	if !math.IsNaN(volume) && !math.IsInf(volume, 0) {
		p.set("volume", decimal(100*max(0, min(volume, 1))), "Volume")
	}
}
func (p *mpvPlayer) ClosedDone() <-chan struct{} { return p.done }
func (p *mpvPlayer) Close() {
	p.frameNotifier.Store(nil)
	p.closeOnce.Do(func() { p.closing.Store(true); close(p.stop) })
	// Bound the time the UI may wait even on a wedged network source.
	// The workers retain ownership until their native teardown finishes.
	select {
	case <-p.done:
	case <-time.After(250 * time.Millisecond):
	}
}
func seconds(v float64) time.Duration {
	if v <= 0 || v > 365*24*3600 {
		return 0
	}
	return time.Duration(v * float64(time.Second))
}

func (p *mpvPlayer) controlLoop(path string, wakeID uintptr, remote bool) {
	a, h := p.api, p.handle
	defer func() {
		p.closeOnce.Do(func() { p.closing.Store(true); close(p.stop) })
		a.setWake(h, 0, 0)
		mpvWakeRegistry.Delete(wakeID)
		<-p.renderDone // render context must be freed before the mpv core.
		a.terminate(h)
		// No render worker can publish again after renderDone. Release the
		// mailbox's owned frame storage even if another closure temporarily
		// retains the already retired player.
		p.releaseRetiredFrames()
		close(p.done)
	}()
	var seq uint64
	outstanding := map[uint64]string{}
	var state mpvSnapshot
	state.decoderDrops, state.outputDrops = -1, -1
	state.cachePercent = -1
	started := time.Now()
	openingLimit := 15 * time.Second
	if remote {
		openingLimit = 30 * time.Second
	}
	publish := func() { copyState := state; p.snapshot.Store(&copyState) }
	var trackBusy uint64
	var pendingTracks []mpvAction
	send := func(action mpvAction) {
		serial := serialTrackAction(action)
		if serial && trackBusy != 0 {
			if len(pendingTracks) >= 64 {
				state.notice = "Track selection busy; reopen the menu and retry."
				if action.description == "Subtitle encoding" || action.description == "Reload subtitles" {
					p.wantedSubtitleEncoding.Store(nil)
				}
			} else {
				pendingTracks = append(pendingTracks, action)
			}
			return
		}
		if action.description == "Reload subtitles" {
			// Resolve the currently selected external track after all earlier
			// lane actions have actually replied; reloading can renumber IDs.
			id := int64(0)
			for _, tr := range readMPVTracks(a, h) {
				if tr.Kind == "sub" && tr.External && tr.Selected {
					id = tr.ID
					break
				}
			}
			if id == 0 {
				return
			}
			action.args = []string{"sub-reload", strconv.FormatInt(id, 10)}
		}
		if action.description == "Add audio" {
			// Capture the actual embedded track immediately before the
			// attachment, after earlier selections in the same lane.
			for _, tr := range readMPVTracks(a, h) {
				if tr.Kind == "audio" && tr.Selected && !tr.External {
					p.originalAudio.Store(tr.ID)
					break
				}
			}
		}
		if action.description == "Restore original audio" {
			wanted, first, found := p.originalAudio.Load(), int64(0), false
			for _, tr := range readMPVTracks(a, h) {
				if tr.Kind == "audio" && !tr.External {
					if first == 0 {
						first = tr.ID
					}
					if tr.ID == wanted {
						found = true
					}
				}
			}
			if !found {
				wanted = first
			}
			value := "no"
			if wanted > 0 {
				value = strconv.FormatInt(wanted, 10)
			}
			action.args = []string{"set", "aid", value}
		}
		if action.track != nil {
			current, ok := resolveTrackSelection(*action.track, readMPVTracks(a, h))
			if !ok {
				state.notice = "Track selection failed: track changed; reopen the menu."
				return
			}
			action.args = []string{"set", action.args[1], strconv.FormatInt(current.ID, 10)}
		}
		if action.coalesce == "audio-device" {
			state.audioOutput = readMPVAudioOutputs(a, h)
			if len(action.args) != 3 || !audioOutputListed(state.audioOutput.devices, action.args[2]) {
				state.notice = "Audio output failed: device no longer available."
				return
			}
		}
		if len(outstanding) >= 128 {
			state.notice = "Playback is busy; retry the action."
			return
		}
		seq++
		if e := a.enqueue(h, seq, action.args); e != nil {
			if action.description == "Subtitle encoding" || action.description == "Reload subtitles" {
				p.wantedSubtitleEncoding.Store(nil)
			}
			if action.description == "Open video" {
				state.err = e.Error()
			} else {
				state.notice = action.description + " failed: " + e.Error()
			}
			return
		}
		outstanding[seq] = action.description
		if serial {
			trackBusy = seq
		}
	}
	// Keep auto-copy decode on both renderers until real GPU/Wayland
	// device interop is certified. The offscreen EGL context does not
	// have the window system's native display required by direct decode.
	if p.rendererKind == "gl" {
		// GL's native rotation path is supported. The Debian libmpv SW
		// renderer asserts on some rotated frame crops, so software keeps
		// this native option disabled and uses a decoded video filter.
		send(mpvAction{description: "Video metadata rotation", args: []string{"set", "video-rotate", "0"}})
	}
	send(mpvAction{description: "Open video", args: []string{"loadfile", path, "replace"}})
	publish()
	ticker := time.NewTicker(40 * time.Millisecond)
	defer ticker.Stop()
	nextTracks := time.Time{}
	nextAudioOutputs := time.Time{}
	inspectSubtitleText := os.Getenv("TONTON_MPV_TEST_SUB_TEXT") == "1"
	orientationRead := false
	for {
		select {
		case <-p.stop:
			return
		case <-p.commandWake:
			for _, cmd := range p.batch() {
				send(cmd)
			}
		case <-p.eventSignal:
		case <-ticker.C:
			// Poll even without events: property reads reflect actual decoder
			// progress rather than optimistically reporting requested seeks.
		}
		for n := 0; n < 256; n++ {
			ev := a.waitEvent(h, 0)
			if ev == nil || ev.id == mpvNone {
				break
			}
			switch ev.id {
			case 2: // MPV_EVENT_LOG_MESSAGE; explicitly opt-in for local diagnosis.
				if os.Getenv("TONTON_MPV_DEBUG") != "" && ev.data != nil {
					m := (*struct {
						prefix, level, text *byte
						severity            int32
					})(ev.data)
					fmt.Fprintf(os.Stderr, "mpv[%s/%s] %s", mpvCString(m.prefix, 80), mpvCString(m.level, 40), mpvCString(m.text, 2048))
				}
			case mpvShutdown:
				state.ended = true
				publish()
				return
			case mpvCommandReply:
				desc := outstanding[ev.reply]
				delete(outstanding, ev.reply)
				if ev.errorCode < 0 {
					if desc == "Subtitle encoding" || desc == "Reload subtitles" {
						p.wantedSubtitleEncoding.Store(nil)
					}
					if desc == "Open video" {
						state.err = a.err(ev.errorCode).Error()
					} else if desc != "" {
						state.notice = desc + " failed: " + a.err(ev.errorCode).Error()
					}
				} else if desc == "Add audio" || desc == "Add subtitles" {
					state.notice = desc + " ready."
				} else if desc == "Audio output" {
					state.notice = "Audio output requested."
				} else if p.rendererKind == "sw" && strings.HasPrefix(desc, "Video rotation ") {
					if n, err := strconv.Atoi(strings.TrimPrefix(desc, "Video rotation ")); err == nil {
						state.videoView.Rotation = n
					}
				}
				nextTracks = time.Time{}
				if strings.HasPrefix(desc, "Video ") || strings.HasPrefix(desc, "Subtitle ") || desc == "Add subtitles" || desc == "Select sub" || desc == "Disable sub" || desc == "Reload subtitles" {
					// Subtitle/video changes while paused need a newly
					// displayed image even without a transport frame tick.
					p.requestRedraw()
				}
				if desc == "Audio output" {
					nextAudioOutputs = time.Time{}
				}
				if ev.reply == trackBusy {
					trackBusy = 0
					for trackBusy == 0 && len(pendingTracks) > 0 {
						next := pendingTracks[0]
						pendingTracks[0] = mpvAction{}
						pendingTracks = pendingTracks[1:]
						send(next)
					}
				}
			case mpvEndFile:
				if ev.data != nil {
					end := (*mpvEnd)(ev.data)
					if end.reason == 4 {
						if e := a.err(end.errorCode); e != nil {
							state.err = e.Error()
						} else {
							state.err = "mpv: playback failed"
						}
					} else if end.reason == 0 {
						state.ended = true
					}
				}
			case mpvFileLoaded:
				state.chapters = readMPVChapters(a, h)
				state.ended = false
				state.ready = true
				nextTracks = time.Time{}
				nextAudioOutputs = time.Time{}
			case mpvPlaybackRestart:
				// Seek completion must refresh a paused image even if the
				// native update callback was coalesced during a hidden/resize
				// transition. Epochs avoid losing a request during rendering.
				p.requestRedraw()
				nextTracks = time.Time{}
			}
		}
		state.pendingTrackMutations = len(pendingTracks)
		if trackBusy != 0 {
			state.pendingTrackMutations++
		}
		if e := p.renderFailure.Load(); e != nil && state.err == "" {
			state.err = *e
		}
		if state.err == "" && !p.frameReady.Load() && time.Since(started) > openingLimit {
			state.err = "mpv: no decoded video frame before opening timeout"
		}
		if state.ready {
			if remote {
				// libmpv's cache pause is distinct from the user's requested
				// pause. Report only native cache state and optional estimate.
				state.cachePaused = a.flag(h, "paused-for-cache")
				if state.cachePaused {
					state.cachePercent = int(min(100, a.optionalCounter(h, "cache-buffering-state")))
				} else {
					state.cachePercent = -1
				}
			}
			state.pos = seconds(a.num(h, "time-pos"))
			state.dur = seconds(a.num(h, "duration"))
			state.width = int(a.integer(h, "video-params/w"))
			state.height = int(a.integer(h, "video-params/h"))
			if !orientationRead && state.width > 0 && state.height > 0 {
				orientationRead = true
				angle := int(a.integer(h, "video-params/rotate"))
				if angle == 0 {
					angle = int(a.integer(h, "current-tracks/video/demux-rotation"))
				}
				angle = (angle%360 + 360) % 360
				if angle%90 == 0 {
					state.sourceRotation = angle
					if p.rendererKind == "sw" && angle != 0 {
						send(mpvAction{coalesce: "video-rotation", description: "Video metadata rotation", args: []string{"vf", "set", swRotationFilter(angle)}})
					}
				} else if p.rendererKind == "sw" {
					state.notice = "Unusual source rotation is unavailable in software mode."
				}
			}
			if a.flag(h, "eof-reached") {
				state.ended = true
			}
			if time.Now().After(nextAudioOutputs) {
				state.audioOutput = readMPVAudioOutputs(a, h)
				nextAudioOutputs = time.Now().Add(2 * time.Second)
			}
			if time.Now().After(nextTracks) {
				state.tracks = readMPVTracks(a, h)
				state.loopRange = readMPVLoop(a, h)
				v := readVideoView(a, h)
				if p.rendererKind == "sw" {
					v.Rotation = state.videoView.Rotation
				}
				state.videoView = v
				state.audioDelay = a.num(h, "audio-delay")
				state.subtitleDelay = a.num(h, "sub-delay")
				state.subtitleFontSize = a.num(h, "sub-font-size")
				state.subtitlePosition = a.num(h, "sub-pos")
				state.subtitleEncoding = mpvLabel(a.str(h, "sub-codepage"))
				if inspectSubtitleText {
					state.testSubtitleText = a.str(h, "sub-text")
				}
				state.subtitleOverride = mpvLabel(a.str(h, "sub-ass-override"))
				state.hwdecCurrent = mpvLabel(a.str(h, "hwdec-current"))
				state.decoderDrops = a.optionalCounter(h, "decoder-frame-drop-count")
				state.outputDrops = a.optionalCounter(h, "frame-drop-count")
				nextTracks = time.Now().Add(400 * time.Millisecond)
			}
		}
		publish()
	}
}
func readMPVTracks(a *mpvAPI, h uintptr) []mediaTrack {
	n := int(min(128, max(0, a.integer(h, "track-list/count"))))
	tracks := make([]mediaTrack, 0, n)
	for i := 0; i < n; i++ {
		prefix := "track-list/" + strconv.Itoa(i) + "/"
		kind := a.str(h, prefix+"type")
		if kind != "audio" && kind != "sub" {
			continue
		}
		id := a.integer(h, prefix+"id")
		if id <= 0 {
			continue
		}
		track := mediaTrack{ID: id, Kind: kind, Title: mpvLabel(a.str(h, prefix+"title")), Language: mpvLabel(a.str(h, prefix+"lang")), Codec: mpvLabel(a.str(h, prefix+"codec")), Selected: a.flag(h, prefix+"selected"), External: a.flag(h, prefix+"external"), Forced: a.flag(h, prefix+"forced")}
		if track.External {
			if name := a.str(h, prefix+"external-filename"); name != "" {
				hash := sha256.Sum256([]byte(name))
				copy(track.SourceKey[:], hash[:16])
			}
		}
		if kind == "audio" {
			track.Channels = int(a.integer(h, prefix+"demux-channel-count"))
			if track.Channels == 0 {
				track.Channels = int(a.integer(h, prefix+"audio-channels"))
			}
			if track.Channels < 0 || track.Channels > 32 {
				track.Channels = 0
			}
			track.Layout = mpvLabel(a.str(h, prefix+"demux-channels"))
		}
		tracks = append(tracks, track)
	}
	return tracks
}
func (p *mpvPlayer) Tracks() []mediaTrack { return p.state().tracks }
func (p *mpvPlayer) Diagnostics() playbackDiagnostics {
	state := p.state()
	hw := state.hwdecCurrent
	if hw == "no" {
		hw = "Software"
	} else if hw == "" {
		hw = "Not reported"
	}
	out := p.renderedTarget.Load()
	return playbackDiagnostics{SurfaceWidth: int(out >> 32), SurfaceHeight: int(out & 0xffffffff), Engine: "libmpv", Renderer: p.rendererDescription, Hardware: hw, DecodedDrops: state.decoderDrops, OutputDrops: state.outputDrops, Rendered: p.frameCount.Load(), UIReplaced: p.uiReplaced.Load(), HiddenSkipped: p.hiddenSkipped.Load(), UIConsumed: p.uiConsumed.Load()}
}
func (p *mpvPlayer) LastNotice() string { return p.state().notice }
func resolveTrackSelection(want mediaTrack, available []mediaTrack) (mediaTrack, bool) {
	match := func(tr mediaTrack) bool {
		return tr.Kind == want.Kind && tr.Title == want.Title && tr.Language == want.Language && tr.Codec == want.Codec && tr.External == want.External && tr.SourceKey == want.SourceKey
	}
	// ID and identity must still agree. A uniquely identifiable external
	// source can be remapped when native reload changed its numeric ID.
	for _, tr := range available {
		if tr.ID == want.ID && match(tr) {
			return tr, true
		}
	}
	if want.External && want.SourceKey != ([16]byte{}) {
		var candidate mediaTrack
		count := 0
		for _, tr := range available {
			if match(tr) {
				candidate = tr
				count++
			}
		}
		if count == 1 {
			return candidate, true
		}
	}
	return mediaTrack{}, false
}
func (p *mpvPlayer) SelectTrack(kind string, id int64) bool {
	prop := ""
	switch kind {
	case "audio":
		prop = "aid"
	case "sub":
		prop = "sid"
	default:
		return false
	}
	if id == 0 {
		return p.set(prop, "no", "Disable "+kind)
	}
	for _, track := range p.Tracks() {
		if track.Kind == kind && track.ID == id {
			want := track
			return p.queueAction(mpvAction{coalesce: prop, description: "Select " + kind, args: []string{"set", prop, strconv.FormatInt(id, 10)}, track: &want})
		}
	}
	return false
}
func mediaFile(path string) (string, bool) {
	abs, e := filepath.Abs(path)
	if e != nil {
		return "", false
	}
	s, e := os.Stat(abs)
	return abs, e == nil && s.Mode().IsRegular()
}
func (p *mpvPlayer) AddExternalAudio(path string) bool {
	abs, ok := mediaFile(path)
	if !ok || !allowedExternalAudio(abs) {
		return false
	}
	return p.queueAction(mpvAction{description: "Add audio", args: []string{"audio-add", abs, "select"}})
}
func (p *mpvPlayer) AddExternalSubtitle(path string) bool {
	abs, ok := mediaFile(path)
	if !ok {
		return false
	}
	st, e := os.Stat(abs)
	if e != nil || st.Size() > 8<<20 {
		return false
	}
	switch strings.ToLower(filepath.Ext(abs)) {
	case ".srt", ".vtt", ".ass", ".ssa":
	default:
		return false
	}
	return p.queueAction(mpvAction{description: "Add subtitles", args: []string{"sub-add", abs, "select"}})
}
func allowedExternalAudio(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".wav", ".mp3", ".flac", ".aac", ".m4a", ".ogg", ".opus", ".ac3", ".eac3", ".dts", ".ape", ".aiff", ".aif", ".mka", ".mkv", ".webm", ".mp4", ".mov", ".wma":
		return true
	}
	return false
}
func (p *mpvPlayer) OriginalAudio() bool {
	// Resolve after any submitted attachment and embedded selection.
	return p.queueAction(mpvAction{description: "Restore original audio", args: []string{"set", "aid", "no"}})
}

func (p *mpvPlayer) AudioDelay(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && p.set("audio-delay", decimal(max(-30, min(30, v))), "Audio delay")
}
func (p *mpvPlayer) SubtitleDelay(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && p.set("sub-delay", decimal(max(-30, min(30, v))), "Subtitle delay")
}
func (p *mpvPlayer) SubtitleAppearance(v subtitleAppearance) bool {
	// Preserve ASS styles unless the user explicitly enables overrides.
	override := "no"
	if v.OverrideASS {
		override = "force"
	}
	settings := [][2]string{{"sub-ass-override", override}, {"sub-font-size", strconv.Itoa(max(18, min(80, v.Size)))}, {"sub-pos", strconv.Itoa(max(0, min(100, v.Position)))}, {"sub-color", v.Color}, {"sub-back-color", v.Background}}
	for _, pair := range settings {
		if pair[1] != "" && !p.set(pair[0], pair[1], "Subtitle appearance") {
			return false
		}
	}
	if v.Encoding != "" {
		wanted := p.wantedSubtitleEncoding.Load()
		if wanted == nil || !strings.EqualFold(v.Encoding, *wanted) {
			// Compare the last submitted setting, not a lagging native
			// snapshot. A fast A→B→A must still submit the final A.
			encoding := v.Encoding
			p.wantedSubtitleEncoding.Store(&encoding)
			if !p.set("sub-codepage", v.Encoding, "Subtitle encoding") {
				p.wantedSubtitleEncoding.CompareAndSwap(&encoding, nil)
				return false
			}
			// The serial control lane resolves the actual selected external
			// subtitle after the encoding write, not from a stale UI snapshot.
			if !p.queueAction(mpvAction{description: "Reload subtitles", args: []string{"sub-reload"}}) {
				p.wantedSubtitleEncoding.CompareAndSwap(&encoding, nil)
				return false
			}
		}
	}

	return true
}

func (p *mpvPlayer) renderLoop(mode string, init chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(p.renderDone)
	a := p.api
	var gl *offscreenGL
	var ctx uintptr
	if shouldTryOpenGL(mode) {
		var e error
		gl, e = newOffscreenGL(mode == "gl")
		if e == nil {
			ctx, e = gl.createMPVRenderer(a, p.handle)
			if e != nil {
				gl.Close()
				gl = nil
			}
		}
		if e != nil && mode == "gl" {
			init <- e
			return
		}
	}
	if gl == nil {
		// libmpv SW renderer works on a headless Debian system without EGL.
		apiType := []byte{'s', 'w', 0}
		params := []mpvRenderParam{{kind: mpvRenderAPI, data: unsafe.Pointer(&apiType[0])}, {}}
		e := a.err(a.renderCreate(&ctx, p.handle, &params[0]))
		runtime.KeepAlive(apiType)
		runtime.KeepAlive(params)
		if e != nil {
			init <- e
			return
		}
		p.rendererKind, p.rendererDescription = "sw", "Software surface"
	} else {
		p.rendererKind, p.rendererDescription = "gl", "OpenGL readback: "+gl.description
	}
	p.renderer = ctx
	cb, wakeID := mpvRegisterWake(p.renderSignal)
	a.renderWake(ctx, cb, wakeID)
	defer func() {
		a.renderWake(ctx, 0, 0)
		mpvWakeRegistry.Delete(wakeID)
		a.renderFree(ctx)
		if gl != nil {
			gl.Close()
		}
	}()
	init <- nil

	var swapRow []byte
	var oldTarget uint64
	var failures int
	rgb := []byte{'r', 'g', 'b', '0', 0}
	for {
		select {
		case <-p.stop:
			return
		case <-p.renderSignal:
		}
		select {
		case <-p.stop:
			return
		default:
		}
		flags := a.renderUpdate(ctx)
		target := p.target.Load()
		resized := target != oldTarget
		stale := p.staleSurface.Load()
		epoch := p.redrawWanted.Load()
		forced := epoch != p.redrawDone.Load()
		if flags&1 == 0 && ((!resized && !stale && !forced) || !p.frameReady.Load()) {
			continue
		}
		if gl == nil && p.Playing() && p.frameReady.Load() && p.surfaceHidden.Load() {
			// The actual native window is hidden/minimized. Maintain decoder
			// timing without rendering into visible pixels.
			if flags&1 != 0 {
				skip := int32(1)
				params := []mpvRenderParam{{kind: 13, data: unsafe.Pointer(&skip)}, {}}
				if a.render(ctx, &params[0]) >= 0 {
					p.hiddenSkipped.Add(1)
				}
				runtime.KeepAlive(skip)
				runtime.KeepAlive(params)
			}
			p.staleSurface.Store(true)
			continue
		}
		w, h := int(target>>32), int(target&0xffffffff)
		if w < 2 || h < 2 {
			continue
		}
		// Width is rounded to sixteen pixels; the aligned contiguous RGBA
		// allocation is borrowed directly by MyGo's bitmap. No frame-sized
		// staging copy is required for the CPU renderer.
		frame := p.frameBuffer(w, h)
		stride := uintptr(frame.Stride)
		var renderErr error
		if gl != nil {
			renderErr = gl.readFrame(a, ctx, w, h, frame.Pix)
			// GL reads framebuffer rows from bottom to top. Flip in place
			// using just one row of temporary storage.
			if renderErr == nil {
				if cap(swapRow) < frame.Stride {
					swapRow = make([]byte, frame.Stride)
				}
				rowSize := frame.Stride
				swapRow = swapRow[:rowSize]
				for y := 0; y < h/2; y++ {
					top := frame.Pix[y*rowSize : (y+1)*rowSize]
					bottom := frame.Pix[(h-1-y)*rowSize : (h-y)*rowSize]
					copy(swapRow, top)
					copy(top, bottom)
					copy(bottom, swapRow)
				}
			}
		} else {
			sz := [2]int32{int32(w), int32(h)}
			params := []mpvRenderParam{
				{kind: mpvRenderSize, data: unsafe.Pointer(&sz[0])},
				{kind: mpvRenderFormat, data: unsafe.Pointer(&rgb[0])},
				{kind: mpvRenderStride, data: unsafe.Pointer(&stride)},
				{kind: mpvRenderPointer, data: unsafe.Pointer(&frame.Pix[0])}, {},
			}
			renderErr = a.err(a.render(ctx, &params[0]))
			runtime.KeepAlive(rgb)
			runtime.KeepAlive(params)
		}
		runtime.KeepAlive(frame)
		if renderErr != nil {
			p.recycleFrame(frame)
			failures++
			if failures >= 3 {
				message := "Video renderer failed: " + renderErr.Error()
				p.renderFailure.Store(&message)
			}
			continue
		}
		failures = 0
		oldTarget = target
		p.renderedTarget.Store(target)
		p.redrawDone.Store(epoch)
		p.staleSurface.Store(false)
		// rgb0's final channel is undefined; always publish opaque RGBA.
		for i := 3; i < len(frame.Pix); i += 4 {
			frame.Pix[i] = 255
		}
		p.frameMu.Lock()
		if p.latest != nil {
			p.uiReplaced.Add(1)
			p.recycleFrameLocked(p.latest)
		}
		p.latest = frame
		p.frameMu.Unlock()
		p.frameReady.Store(true)
		p.frameCount.Add(1)
		if !p.surfaceHidden.Load() && !p.closing.Load() {
			if notify := p.frameNotifier.Load(); notify != nil {
				(*notify)()
			}
		}
	}
}

const maxFreeFrameBytes int64 = 48 << 20

func (p *mpvPlayer) frameBuffer(w, h int) *image.RGBA {
	p.frameMu.Lock()
	for len(p.freeFrames) > 0 {
		i := len(p.freeFrames) - 1
		frame := p.freeFrames[i]
		p.freeFrames[i] = nil
		p.freeFrames = p.freeFrames[:i]
		p.freeFrameBytes -= int64(len(frame.Pix))
		if frame.Rect.Dx() == w && frame.Rect.Dy() == h {
			p.frameMu.Unlock()
			return frame
		}
	}
	p.frameMu.Unlock()
	// Never allocate a large new surface while the UI needs the mailbox lock.
	size := w * h * 4
	raw := make([]byte, size+63)
	offset := int((-uintptr(unsafe.Pointer(&raw[0]))) & 63)
	return &image.RGBA{Pix: raw[offset : offset+size], Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
}
func (p *mpvPlayer) recycleFrameLocked(frame *image.RGBA) {
	if frame == nil {
		return
	}
	size := int64(len(frame.Pix))
	if len(p.freeFrames) < 3 && size <= maxFreeFrameBytes-p.freeFrameBytes {
		p.freeFrames = append(p.freeFrames, frame)
		p.freeFrameBytes += size
	}
}
func (p *mpvPlayer) recycleFrame(frame *image.RGBA) {
	p.frameMu.Lock()
	defer p.frameMu.Unlock()
	p.recycleFrameLocked(frame)
}

func (p *mpvPlayer) releaseRetiredFrames() {
	p.frameMu.Lock()
	p.latest, p.displayed = nil, nil
	p.freeFrames = nil
	p.freeFrameBytes = 0
	p.frameMu.Unlock()
}

// UI-thread ownership, just as Surface and Bitmap.Update. Do not destroy
// the Bitmap itself: a previously built scene may still have its own
// reference while the next native frame is being drawn.
func (p *mpvPlayer) RetireSurface() {
	p.bitmap = nil
}

// Called on the UI owner. Allocate outside the mailbox lock and copy the
// exact consumed raster (video plus any native subtitle/letterbox), never
// an unconsumed frame or a later-recycled buffer.
func (p *mpvPlayer) CaptureDisplayedFrame() *image.RGBA {
	p.frameMu.Lock()
	src := p.displayed
	if p.closing.Load() || !validCapturedFrame(src) {
		p.frameMu.Unlock()
		return nil
	}
	bounds := src.Bounds()
	p.frameMu.Unlock()
	out := image.NewRGBA(bounds)
	p.frameMu.Lock()
	defer p.frameMu.Unlock()
	if p.closing.Load() || p.displayed != src {
		return nil
	}
	copy(out.Pix, src.Pix[:len(out.Pix)])
	return out
}
func surfaceSize(w, h float32) (int, int) { return surfaceSizeQuality(w, h, videoQualityAuto) }
func surfaceSizeQuality(w, h float32, quality int) (int, int) {
	maxW, maxH := 1920, 1080
	switch quality {
	case videoQualityPerformance:
		maxW, maxH = 1280, 720
	case videoQualityFull:
		maxW, maxH = 3840, 2160
	}
	wi, hi := max(2, int(w)), max(2, int(h))
	if scale := min(1., min(float64(maxW)/float64(wi), float64(maxH)/float64(hi))); scale < 1 {
		wi = max(2, int(float64(wi)*scale))
		hi = max(2, int(float64(hi)*scale))
	}
	wi = min(maxW, max(16, (wi+15)&^15))
	return wi, hi
}

func (p *mpvPlayer) requestRedraw() {
	p.redrawWanted.Add(1)
	select {
	case p.renderSignal <- struct{}{}:
	default:
	}
}
func (p *mpvPlayer) SetFrameNotifier(notify func()) {
	if notify == nil {
		p.frameNotifier.Store(nil)
		return
	}
	if p.closing.Load() {
		return
	}
	p.frameNotifier.Store(&notify)
}
func (p *mpvPlayer) SetSurfaceHidden(hidden bool) {
	if previous := p.surfaceHidden.Swap(hidden); previous && !hidden {
		p.requestRedraw()
	}
}
func (p *mpvPlayer) Surface(c *ui.Context, w, h float32) ui.Element {
	if p.closing.Load() {
		return ui.Row(c).Absolute().Left(0).Top(0).Size(w, h).Background(ui.Hex("#000000"))
	}
	wi, hi := surfaceSizeQuality(w*c.Zoom(), h*c.Zoom(), int(p.quality.Load()))
	target := uint64(wi)<<32 | uint64(hi)
	if p.target.Swap(target) != target {
		p.requestRedraw()
	} else if p.staleSurface.Load() || p.redrawWanted.Load() != p.redrawDone.Load() {
		select {
		case p.renderSignal <- struct{}{}:
		default:
		}
	}
	p.frameMu.Lock()
	frame := p.latest
	p.latest = nil
	p.frameMu.Unlock()
	if frame != nil {
		p.uiConsumed.Add(1)
		if p.bitmap == nil {
			p.bitmap = ui.NewBitmap(frame)
		} else {
			p.bitmap.Update(frame)
		}
		p.frameMu.Lock()
		if !p.closing.Load() {
			p.recycleFrameLocked(p.displayed)
			p.displayed = frame
		}
		p.frameMu.Unlock()
	}
	if p.Playing() && p.frameNotifier.Load() == nil {
		// Headless Tester and other non-window users still need a timer.
		// Real MyGo windows instead receive coalesced frame notifications.
		c.After(16 * time.Millisecond)
	}
	if p.bitmap == nil {
		return ui.Row(c).Absolute().Left(0).Top(0).Size(w, h).Background(ui.Hex("#000000"))
	}
	return ui.Image(c, p.bitmap).Absolute().Left(0).Top(0).Size(w, h).Fit(ui.Contain)
}
