//go:build tonton_smoke && linux && (amd64 || arm64)

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime/debug"
	"time"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
)

// Dev diagnostic only. glibc can retain free native heap pages; Go's GC
// cannot identify/release them. Ask glibc to trim only after normal decoder
// teardown, never during app operation or real playback.
func trimNativeAllocator() int32 {
	handle, e := purego.Dlopen("libc.so.6", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if e != nil {
		return -1
	}
	defer purego.Dlclose(handle)
	addr, e := purego.Dlsym(handle, "malloc_trim")
	if e != nil {
		return -1
	}
	var trim func(uintptr) int32
	purego.RegisterFunc(&trim, addr)
	return trim(0)
}

// Compare the effects of the same repeated decoder reopen workload with
// and without a fullscreen transition. Fresh processes, actual native
// consumed video frames, no user data and no physical GPU claim.
func (a *app) startWindowAllocatorBenchmark(mode string) {
	resize := mode == "reopen-resize"
	if !resize && mode != "reopen-only" {
		fmt.Fprintln(os.Stderr, "ALLOCATOR_BENCH_FAIL invalid mode")
		a.win.Close()
		return
	}
	if a.now == "" {
		fmt.Fprintln(os.Stderr, "ALLOCATOR_BENCH_FAIL local source missing")
		a.win.Close()
		return
	}
	path := a.now
	begin := time.Now()
	deadline := begin.Add(5 * time.Minute)
	phaseAt := begin
	var baseline, peak int64
	var oldClosed <-chan struct{}
	var reopens, fullscreenChanges int
	var previousConsumed uint64
	var requestedFullscreen, awaitFullscreen bool
	const targetReopens = 24
	fail := func(reason string) {
		fmt.Fprintf(os.Stderr, "ALLOCATOR_BENCH_FAIL %s mode=%s reopens=%d\n", reason, mode, reopens)
		a.win.Close()
	}
	marker := func(p *mpvPlayer) bool {
		p.frameMu.Lock()
		defer p.frameMu.Unlock()
		f := p.displayed
		if f == nil {
			return false
		}
		c := f.RGBAAt(f.Rect.Dx()/2, f.Rect.Dy()/2)
		r, g, b := int(c.R), int(c.G), int(c.B)
		return r > 60 && r > 2*g && r > 2*b || g > 60 && g > 2*r && g > 2*b || b > 60 && b > 2*r && b > 2*g
	}
	var check func()
	check = func() {
		if a.win == nil || a.win.IsDestroyed() {
			return
		}
		if time.Now().After(deadline) {
			fail("deadline")
			return
		}
		p, ok := a.p.(*mpvPlayer)
		if !ok || p.Err() != nil {
			fail("decoder unavailable")
			return
		}
		rss := smokeRSS()
		peak = max(peak, rss)
		if oldClosed != nil {
			select {
			case <-oldClosed:
				oldClosed = nil
			default:
				if time.Since(phaseAt) > 8*time.Second {
					fail("retired decoder still alive")
					return
				}
				time.AfterFunc(75*time.Millisecond, func() { mygo.RunOnMain(check) })
				return
			}
		}
		d := p.Diagnostics()
		ready := a.loaded && p.Ready() && a.win.IsVisible() && p.Position() > 250*time.Millisecond && d.UIConsumed > 3 && marker(p)
		if !ready {
			if time.Since(phaseAt) > 15*time.Second {
				fail("native marker not consumed")
				return
			}
			time.AfterFunc(75*time.Millisecond, func() { mygo.RunOnMain(check) })
			return
		}
		if baseline == 0 {
			baseline = rss
			logNativeMemory("allocator_baseline_"+mode, time.Since(begin), reopens, peak)
		}
		if resize && !awaitFullscreen {
			requestedFullscreen = !a.win.IsFullScreen()
			previousConsumed = d.UIConsumed
			a.setFullscreen(requestedFullscreen)
			awaitFullscreen = true
			fullscreenChanges++
			phaseAt = time.Now()
			time.AfterFunc(75*time.Millisecond, func() { mygo.RunOnMain(check) })
			return
		}
		if awaitFullscreen && (a.win.IsFullScreen() != requestedFullscreen || d.UIConsumed < previousConsumed+2) {
			if time.Since(phaseAt) > 10*time.Second {
				fail("fullscreen not observed")
				return
			}
			time.AfterFunc(75*time.Millisecond, func() { mygo.RunOnMain(check) })
			return
		}
		if reopens%4 == 0 {
			logNativeMemory("allocator_running_"+mode, time.Since(begin), reopens, peak)
		}
		if reopens >= targetReopens {
			before := smokeRSS()
			logNativeMemory("allocator_before_stop_"+mode, time.Since(begin), reopens, peak)
			closed := p.ClosedDone()
			a.stop()
			a.win.Invalidate()
			go func() {
				select {
				case <-closed:
				case <-time.After(8 * time.Second):
					mygo.RunOnMain(func() { fail("final decoder did not close") })
					return
				}
				time.Sleep(2 * time.Second)
				debug.FreeOSMemory()
				time.Sleep(time.Second)
				afterGC := smokeRSS()
				logNativeMemory("allocator_after_go_gc_"+mode, time.Since(begin), reopens, peak)
				result := trimNativeAllocator()
				time.Sleep(time.Second)
				afterTrim := smokeRSS()
				logNativeMemory("allocator_after_native_trim_"+mode, time.Since(begin), reopens, peak)
				mygo.RunOnMain(func() {
					row := map[string]any{"mode": mode, "reopens": reopens, "fullscreen": fullscreenChanges, "baseline_rss_kib": baseline, "peak_rss_kib": peak, "before_stop_rss_kib": before, "after_go_gc_rss_kib": afterGC, "after_malloc_trim_rss_kib": afterTrim, "malloc_trim_return": result}
					b, _ := json.Marshal(row)
					fmt.Println("ALLOCATOR_BENCH_RESULT " + string(b))
					a.win.Close()
				})
			}()
			return
		}
		oldClosed = p.ClosedDone()
		if !a.playFromStart(path) {
			fail("reopen failed")
			return
		}
		reopens++
		awaitFullscreen = false
		phaseAt = time.Now()
		time.AfterFunc(75*time.Millisecond, func() { mygo.RunOnMain(check) })
	}
	time.AfterFunc(75*time.Millisecond, func() { mygo.RunOnMain(check) })
}
