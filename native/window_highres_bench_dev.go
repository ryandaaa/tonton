//go:build tonton_smoke && linux && (amd64 || arm64)

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

// Actual native software-compositor benchmark, on the same 4K synthetic
// source in two fresh processes. A slow result is reported, not silently
// discarded or advertised as physical GPU/display performance.
func (a *app) startWindowHighResBenchmark(mode string) {
	quality, expW, expH := videoQualityAuto, 1920, 1080
	if mode == "full" {
		quality, expW, expH = videoQualityFull, 3840, 2160
	} else if mode != "auto" && mode != "auto1080" {
		fmt.Fprintln(os.Stderr, "HIGHRES_BENCH_FAIL invalid mode")
		a.win.Close()
		return
	}
	p, ok := a.p.(*mpvPlayer)
	if !ok || !a.selectRenderQuality(quality) {
		fmt.Fprintln(os.Stderr, "HIGHRES_BENCH_FAIL decoder unavailable")
		a.win.Close()
		return
	}
	requestedFullscreen := false
	var started time.Time
	var startPos time.Duration
	var first playbackDiagnostics
	var peak, cpu0 int64
	var actualW, actualH int
	var sourceW, sourceH int
	deadline := time.Now().Add(75 * time.Second)
	hz := 0.0
	if b, e := exec.Command("getconf", "CLK_TCK").Output(); e == nil {
		hz, _ = strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
	}
	markerRaster := func() (int, int, bool) {
		p.frameMu.Lock()
		defer p.frameMu.Unlock()
		f := p.displayed
		if f == nil {
			return 0, 0, false
		}
		w, h := f.Rect.Dx(), f.Rect.Dy()
		c := f.RGBAAt(w/2, h/2)
		r, g, b := int(c.R), int(c.G), int(c.B)
		return w, h, r > 60 && r > 2*g && r > 2*b || g > 60 && g > 2*r && g > 2*b || b > 60 && b > 2*r && b > 2*g
	}
	var check func()
	check = func() {
		if a.win == nil || a.win.IsDestroyed() {
			return
		}
		d := p.Diagnostics()
		if p.Err() != nil || time.Now().After(deadline) || a.p != p {
			fmt.Printf("HIGHRES_BENCH_FAIL mode=%s pos=%v raster=%dx%d diag=%+v notice=%q\n", mode, p.Position(), d.SurfaceWidth, d.SurfaceHeight, d, a.notice)
			a.win.Close()
			return
		}
		if !requestedFullscreen && a.win.IsVisible() {
			a.setFullscreen(true)
			requestedFullscreen = true
		}
		if started.IsZero() {
			w, h := p.Size()
			rw, rh, marker := markerRaster()
			if a.loaded && p.Ready() && a.win.IsVisible() && a.win.IsFullScreen() && w == 3840 && h == 2160 && rw >= expW-16 && rh >= expH-16 && marker {
				actualW, actualH = rw, rh
				sourceW, sourceH = w, h
				started = time.Now()
				startPos = p.Position()
				first = d
				peak = smokeRSS()
				cpu0 = smokeCPUTicks()
			}
		} else {
			peak = max(peak, smokeRSS())
			if elapsed := time.Since(started); elapsed >= 10*time.Second {
				media := p.Position() - startPos
				consumed := d.UIConsumed - first.UIConsumed
				rendered := d.Rendered - first.Rendered
				cpu := -1.0
				if end := smokeCPUTicks(); cpu0 >= 0 && end >= cpu0 && hz > 0 {
					cpu = float64(end-cpu0) / hz
				}
				realTime := media.Seconds() >= .9*elapsed.Seconds() && float64(consumed) >= .8*24*elapsed.Seconds()
				res := map[string]any{
					"mode": mode, "source_width": sourceW, "source_height": sourceH,
					"raster_width": actualW, "raster_height": actualH, "final_raster_width": d.SurfaceWidth, "final_raster_height": d.SurfaceHeight,
					"wall_s": elapsed.Seconds(), "media_progress_s": media.Seconds(), "renderer": d.Renderer,
					"rendered": rendered, "ui_consumed": consumed, "ui_replaced": d.UIReplaced - first.UIReplaced,
					"ui_fps": float64(consumed) / elapsed.Seconds(), "peak_rss_kib": peak, "cpu_s": cpu,
					"decoder_drops": d.DecodedDrops, "output_drops": d.OutputDrops, "near_real_time_software": realTime,
				}
				rw, rh, marker := markerRaster()
				if consumed < 1 || rendered < 1 || media <= 0 || !marker || rw < expW-16 || rh < expH-16 {
					fmt.Printf("HIGHRES_BENCH_FAIL actual frame/clock observation failed: %+v\n", res)
					a.win.Close()
					return
				}
				data, _ := json.Marshal(res)
				fmt.Println("HIGHRES_BENCH_RESULT " + string(data))
				a.win.Close()
				return
			}
		}
		time.AfterFunc(100*time.Millisecond, func() { mygo.RunOnMain(check) })
	}
	time.AfterFunc(100*time.Millisecond, func() { mygo.RunOnMain(check) })
}
