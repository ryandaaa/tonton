//go:build tonton_smoke && linux && (amd64 || arm64)

package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

// Only included in explicitly tagged development smoke builds. The private
// compositor/package test checks actual decoder readiness and native UI
// progress; it is not a physical graphics or display-smoothness test.
func (a *app) startWindowSmoke() {
	if os.Getenv("TONTON_NATIVE_SMOKE") != "1" || a.win == nil {
		return
	}
	if os.Getenv("TONTON_NATIVE_LONG_SOAK_MINUTES") != "" {
		a.startWindowLongSoak()
		return
	}
	if mode := os.Getenv("TONTON_NATIVE_HIGHRES_BENCH"); mode != "" {
		a.startWindowHighResBenchmark(mode)
		return
	}
	if mode := os.Getenv("TONTON_NATIVE_ALLOCATOR_BENCH"); mode != "" {
		a.startWindowAllocatorBenchmark(mode)
		return
	}
	if os.Getenv("TONTON_NATIVE_BENCHMARK") == "1" {
		a.startWindowBenchmark()
		return
	}
	deadline := time.Now().Add(18 * time.Second)
	phase := 0
	var at time.Time
	var check func()
	check = func() {
		if a.win == nil || a.win.IsDestroyed() {
			return
		}
		if time.Now().After(deadline) {
			fmt.Fprintln(os.Stderr, "NATIVE_SMOKE_FAIL: window/decoder did not complete", a.notice)
			a.win.Close()
			return
		}
		if a.p != nil && a.loaded && a.p.Ready() && a.p.Err() == nil && a.win.IsVisible() {
			w, h := a.p.Size()
			if w == 320 && h == 180 {
				switch phase {
				case 0:
					if a.p.Position() > 500*time.Millisecond {
						a.setFullscreen(true)
						at = time.Now()
						phase = 1
					}
				case 1:
					if time.Since(at) > 500*time.Millisecond && a.p.Position() > time.Second && a.win.IsFullScreen() {
						a.setFullscreen(false)
						at = time.Now()
						phase = 2
					}
				case 2:
					if time.Since(at) > 500*time.Millisecond && a.p.Position() > 1700*time.Millisecond && !a.win.IsFullScreen() {
						if d, ok := a.p.(diagnosticPlayer); ok {
							diag := d.Diagnostics()
							if diag.Rendered < 5 {
								time.AfterFunc(100*time.Millisecond, func() { mygo.RunOnMain(check) })
								return
							}
							if os.Getenv("TONTON_NATIVE_CLIPBOARD_SMOKE") == "1" {
								if !a.copyPlaybackInformation(a.p) {
									fmt.Fprintln(os.Stderr, "NATIVE_SMOKE_FAIL: diagnostics clipboard write")
									a.win.Close()
									return
								}
								info := mygo.Clipboard.ReadText()
								if !strings.Contains(info, "Tonton "+buildVersion+" playback information") ||
									!strings.Contains(info, "Engine: libmpv") ||
									!strings.Contains(info, "Source: 320 × 180") ||
									strings.Contains(info, a.now) {
									fmt.Fprintln(os.Stderr, "NATIVE_SMOKE_FAIL: diagnostics clipboard content")
									a.win.Close()
									return
								}
								fmt.Println("NATIVE_DIAGNOSTICS_CLIPBOARD_OK")
							}
							fmt.Printf("NATIVE_SMOKE_OK %s %s source=%dx%d time=%v frames=%d\n", diag.Engine, diag.Renderer, w, h, a.p.Position(), diag.Rendered)
						} else {
							fmt.Printf("NATIVE_SMOKE_OK System source=%dx%d time=%v\n", w, h, a.p.Position())
						}
						a.win.Close()
						return
					}
				}
			}
		}
		time.AfterFunc(100*time.Millisecond, func() { mygo.RunOnMain(check) })
	}
	time.AfterFunc(100*time.Millisecond, func() { mygo.RunOnMain(check) })
}
