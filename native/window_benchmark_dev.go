//go:build tonton_smoke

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

func smokeRSS() int64 {
	b, e := os.ReadFile("/proc/self/status")
	if e != nil {
		return -1
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			parts := strings.Fields(line)
			if len(parts) > 1 {
				v, _ := strconv.ParseInt(parts[1], 10, 64)
				return v
			}
		}
	}
	return -1
}
func smokeCPUTicks() int64 {
	b, e := os.ReadFile("/proc/self/stat")
	if e != nil {
		return -1
	}
	s := string(b)
	i := strings.LastIndex(s, ")")
	if i < 0 {
		return -1
	}
	fields := strings.Fields(s[i+1:])
	if len(fields) <= 12 {
		return -1
	}
	// fields begins with state (proc stat field 3); utime/stime are 14/15.
	u, e1 := strconv.ParseInt(fields[11], 10, 64)
	v, e2 := strconv.ParseInt(fields[12], 10, 64)
	if e1 != nil || e2 != nil {
		return -1
	}
	return u + v
}
func (a *app) startWindowBenchmark() {
	p, ok := a.p.(diagnosticPlayer)
	if !ok {
		fmt.Fprintln(os.Stderr, "NATIVE_BENCHMARK_FAIL: advanced player unavailable")
		a.win.Close()
		return
	}
	mode := "notifications"
	if os.Getenv("TONTON_NATIVE_SMOKE_POLL") == "1" {
		if n, ok := a.p.(frameNoticePlayer); ok {
			n.SetFrameNotifier(nil)
		}
		mode = "poll-16ms"
	}
	deadline := time.Now().Add(22 * time.Second)
	var started time.Time
	var startPos time.Duration
	var first playbackDiagnostics
	var cpu0 int64
	var peak int64
	hz := float64(0)
	if b, e := exec.Command("getconf", "CLK_TCK").Output(); e == nil {
		hz, _ = strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
	}
	var check func()
	check = func() {
		if a.win == nil || a.win.IsDestroyed() {
			return
		}
		if time.Now().After(deadline) || a.p == nil || a.p.Err() != nil {
			fmt.Fprintln(os.Stderr, "NATIVE_BENCHMARK_FAIL: playback unavailable", a.notice)
			a.win.Close()
			return
		}
		if started.IsZero() && a.loaded && a.p.Ready() && a.p.Position() > 500*time.Millisecond && a.win.IsVisible() {
			started = time.Now()
			startPos = a.p.Position()
			first = p.Diagnostics()
			cpu0 = smokeCPUTicks()
			peak = smokeRSS()
		}
		if !started.IsZero() {
			peak = max(peak, smokeRSS())
			if time.Since(started) >= 8*time.Second {
				d := p.Diagnostics()
				elapsed := time.Since(started)
				if a.p.Position() < startPos+6*time.Second || d.Rendered < first.Rendered+60 || d.UIConsumed < first.UIConsumed+30 {
					fmt.Fprintln(os.Stderr, "NATIVE_BENCHMARK_FAIL: actual playback stalled or frames not consumed")
					a.win.Close()
					return
				}
				result := map[string]any{"mode": mode, "wall_s": elapsed.Seconds(), "media_progress_s": (a.p.Position() - startPos).Seconds(), "renderer": d.Renderer, "rendered": d.Rendered - first.Rendered, "ui_consumed": d.UIConsumed - first.UIConsumed, "ui_replaced": d.UIReplaced - first.UIReplaced, "peak_rss_kib": peak, "decoder_drops": d.DecodedDrops, "output_drops": d.OutputDrops}
				if end := smokeCPUTicks(); cpu0 >= 0 && end >= cpu0 && hz > 0 {
					result["cpu_s"] = float64(end-cpu0) / hz
				}
				j, _ := json.Marshal(result)
				fmt.Println("NATIVE_BENCHMARK_OK " + string(j))
				a.win.Close()
				return
			}
		}
		time.AfterFunc(100*time.Millisecond, func() { mygo.RunOnMain(check) })
	}
	time.AfterFunc(100*time.Millisecond, func() { mygo.RunOnMain(check) })
}
