//go:build tonton_smoke && linux && (amd64 || arm64)

package main

import (
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

// Samples current process memory and Go heap separately from the high-water
// RSS. smaps_rollup is read only in this isolated benchmark, never in the
// app's normal runtime. Missing platform fields are reported as -1.
func nativeMemoryField(path, key string) int64 {
	data, err := os.ReadFile(path)
	if err != nil {
		return -1
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == key {
			n, err := strconv.ParseInt(fields[1], 10, 64)
			if err == nil {
				return n
			}
		}
	}
	return -1
}
func logNativeMemory(label string, elapsed time.Duration, reopens int, peak int64) {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	const kib = 1024
	fmt.Printf("NATIVE_MEMORY phase=%s elapsed=%v reopens=%d current_RSS_kib=%d peak_RSS_kib=%d PSS_kib=%d PSS_Anon_kib=%d private_dirty_kib=%d Go_HeapAlloc_kib=%d Go_HeapInuse_kib=%d Go_HeapSys_kib=%d Go_HeapReleased_kib=%d Go_StackInuse_kib=%d Go_Sys_kib=%d Go_HeapObjects=%d Go_NumGC=%d goroutines=%d threads=%d\n",
		label, elapsed.Round(time.Second), reopens, smokeRSS(), peak, nativeMemoryField("/proc/self/smaps_rollup", "Pss:"), nativeMemoryField("/proc/self/smaps_rollup", "Pss_Anon:"), nativeMemoryField("/proc/self/smaps_rollup", "Private_Dirty:"),
		m.HeapAlloc/kib, m.HeapInuse/kib, m.HeapSys/kib, m.HeapReleased/kib, m.StackInuse/kib, m.Sys/kib, m.HeapObjects, m.NumGC, runtime.NumGoroutine(), nativeMemoryField("/proc/self/status", "Threads:"))
}

// Dev-only actual window soak in an isolated software compositor. Use the
// same colored-frame marker convention as headless matrix tests. Every
// seek, audio switch and decoder reopen uses the real application path.
func (a *app) startWindowLongSoak() {
	minutes, e := strconv.Atoi(os.Getenv("TONTON_NATIVE_LONG_SOAK_MINUTES"))
	if e != nil || minutes < 1 || minutes > 40 || a.now == "" {
		fmt.Fprintln(os.Stderr, "NATIVE_SOAK_FAIL invalid duration or local source")
		a.win.Close()
		return
	}
	path := a.now
	begin := time.Now()
	deadline := begin.Add(time.Duration(minutes) * time.Minute)
	hardDeadline := deadline.Add(15 * time.Second)
	nextLog := begin
	phase := 0
	phaseAt := begin
	var timeAt time.Time
	var target, startPos time.Duration
	var previousConsumed uint64
	var oldClosed <-chan struct{}
	var seeks, reopens, switches, switchIntents, fullscreenChanges int
	var maxDrops, peak int64
	dropReportingComplete := true
	var requestedTrack int64
	var requestedFullscreen bool
	memoryDiagnostic := os.Getenv("TONTON_NATIVE_MEMORY_DIAG") == "1"
	fail := func(reason string) {
		fmt.Fprintf(os.Stderr, "NATIVE_SOAK_FAIL %s elapsed=%v seeks=%d reopens=%d switches=%d\n", reason, time.Since(begin), seeks, reopens, switches)
		a.win.Close()
	}
	marker := func(p *mpvPlayer) int {
		p.frameMu.Lock()
		defer p.frameMu.Unlock()
		f := p.displayed
		if f == nil {
			return -1
		}
		x, y := f.Rect.Dx()/2, f.Rect.Dy()/2
		px := f.RGBAAt(x, y)
		r, g, b := int(px.R), int(px.G), int(px.B)
		if r > 60 && r > 2*g && r > 2*b {
			return 0
		}
		if g > 60 && g > 2*r && g > 2*b {
			return 1
		}
		if b > 60 && b > 2*r && b > 2*g {
			return 2
		}
		return -1
	}
	var check func()
	check = func() {
		if a.win == nil || a.win.IsDestroyed() {
			return
		}
		if time.Now().After(hardDeadline) {
			fail("cycle exceeded final grace")
			return
		}
		p, ok := a.p.(*mpvPlayer)
		if !ok || p.Err() != nil {
			fail("player/decoder unavailable")
			return
		}
		diag := p.Diagnostics()
		if diag.DecodedDrops < 0 || diag.OutputDrops < 0 {
			if phase == 4 && time.Since(timeAt) > time.Second {
				dropReportingComplete = false
			}
		} else {
			maxDrops = max(maxDrops, diag.DecodedDrops+diag.OutputDrops)
		}
		peak = max(peak, smokeRSS())
		if time.Now().After(nextLog) {
			fmt.Printf("NATIVE_SOAK elapsed=%v seeks=%d reopens=%d switch_sequences=%d switch_intents=%d fullscreen=%d peak_RSS_kib=%d max_decoder_output_drops=%d\n", time.Since(begin).Round(time.Second), seeks, reopens, switches, switchIntents, fullscreenChanges, peak, maxDrops)
			if memoryDiagnostic {
				logNativeMemory("running", time.Since(begin), reopens, peak)
			}
			nextLog = time.Now().Add(time.Minute)
		}
		if phase == 0 {
			if time.Now().After(deadline) {
				if seeks < minutes*4 || reopens == 0 && minutes >= 3 {
					fail("insufficient actual completed stress cycles")
					return
				}
				wall := time.Since(begin)
				finish := func() {
					fmt.Printf("NATIVE_SOAK_OK wall=%v seeks=%d reopens=%d switch_sequences=%d switch_intents=%d fullscreen=%d peak_RSS_kib=%d max_decoder_output_drops=%d drop_reporting_complete=%v\n", wall, seeks, reopens, switches, switchIntents, fullscreenChanges, peak, maxDrops, dropReportingComplete)
					a.win.Close()
				}
				if !memoryDiagnostic {
					finish()
					return
				}
				logNativeMemory("before_stop", wall, reopens, peak)
				closed := p.ClosedDone()
				a.stop()
				a.win.Invalidate()
				go func() {
					select {
					case <-closed:
					case <-time.After(5 * time.Second):
						mygo.RunOnMain(func() { fail("final memory teardown timed out") })
						return
					}
					// Observe retained memory before and after explicit Go
					// collection, only after normal playback has ended.
					time.Sleep(2 * time.Second)
					logNativeMemory("after_stop_before_gc", time.Since(begin), reopens, peak)
					debug.FreeOSMemory()
					time.Sleep(time.Second)
					logNativeMemory("after_stop_go_gc", time.Since(begin), reopens, peak)
					mygo.RunOnMain(finish)
				}()
				return
			}
			if a.loaded && p.Ready() && a.win.IsVisible() {
				if oldClosed != nil {
					select {
					case <-oldClosed:
						oldClosed = nil
						if memoryDiagnostic {
							logNativeMemory("retired_reopen", time.Since(begin), reopens, peak)
						}
					default:
						if time.Since(phaseAt) > 5*time.Second {
							fail("retired decoder teardown timed out")
							return
						}
						time.AfterFunc(100*time.Millisecond, func() { mygo.RunOnMain(check) })
						return
					}
				}
				target = time.Duration((10+seeks*8)%24)*time.Second + 500*time.Millisecond
				previousConsumed = diag.UIConsumed
				p.Pause()
				p.Seek(target)
				phase = 1
				phaseAt = time.Now()
			} else if time.Since(phaseAt) > 12*time.Second {
				fail("new native window/decoder did not become ready")
				return
			}
		} else if phase == 1 {
			delta := p.Position() - target
			if delta >= -250*time.Millisecond && delta <= 250*time.Millisecond && marker(p) == int(target/(2*time.Second))%3 && diag.UIConsumed > previousConsumed {
				seeks++
				p.Play()
				if seeks%3 == 0 {
					requestedTrack = 0
					var originalTrack int64
					for _, track := range p.Tracks() {
						if track.Kind != "audio" {
							continue
						}
						if track.Selected {
							originalTrack = track.ID
						} else if requestedTrack == 0 {
							requestedTrack = track.ID
						}
					}
					// Submit the complete selection sequence before any
					// native reply, exercising coalescing and the reply-ordered
					// lane. Intents are not a count of native transitions. The
					// last requested identity must remain selected after a
					// steady native playback interval, not just transiently.
					if requestedTrack == 0 || originalTrack == 0 ||
						!p.SelectTrack("audio", requestedTrack) ||
						!p.SelectTrack("audio", originalTrack) ||
						!p.SelectTrack("audio", requestedTrack) {
						fail("track sequence unavailable")
						return
					}
					switchIntents += 3
					phase = 2
					phaseAt = time.Now()
				} else {
					phase = 3
				}
			} else if time.Since(phaseAt) > 7*time.Second {
				fail("actual paused seek marker timed out")
				return
			}
		} else if phase == 2 {
			selected := false
			for _, track := range p.Tracks() {
				if track.Kind == "audio" && track.ID == requestedTrack && track.Selected {
					selected = true
				}
			}
			if selected {
				switches++
				phase = 3
			} else if time.Since(phaseAt) > 5*time.Second {
				fail("live track change timed out")
				return
			}
		} else if phase == 3 {
			startPos = p.Position()
			previousConsumed = diag.UIConsumed
			timeAt = time.Now()
			if seeks%5 == 0 {
				requestedFullscreen = !a.win.IsFullScreen()
				a.setFullscreen(requestedFullscreen)
				fullscreenChanges++
			}
			phase = 4
		} else if phase == 4 && time.Since(timeAt) >= 7*time.Second {
			if p.Position() < startPos+4*time.Second || diag.UIConsumed < previousConsumed+20 {
				fail("steady native playback did not advance/consume frames")
				return
			}
			if seeks%3 == 0 {
				settled := false
				for _, track := range p.Tracks() {
					if track.Kind == "audio" && track.ID == requestedTrack && track.Selected {
						settled = true
					}
				}
				if !settled {
					fail("last requested audio track did not remain selected")
					return
				}
			}
			if seeks%5 == 0 && a.win.IsFullScreen() != requestedFullscreen {
				fail("fullscreen transition not observed")
				return
			}
			if seeks%10 == 0 && time.Now().Before(deadline) {
				old := p.ClosedDone()
				if !a.playFromStart(path) {
					fail("decoder reopen failed")
					return
				}
				oldClosed = old
				reopens++
			}
			phase = 0
			phaseAt = time.Now()
		}
		time.AfterFunc(100*time.Millisecond, func() { mygo.RunOnMain(check) })
	}
	time.AfterFunc(100*time.Millisecond, func() { mygo.RunOnMain(check) })
}
