//go:build linux && (amd64 || arm64)

package app

import (
	"errors"
	"fmt"
	"github.com/ebitengine/purego"
	"math"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unsafe"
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
