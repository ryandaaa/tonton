package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Compare exactly the same locally generated file as the libVLC harness.
// Run each backend in a fresh process. No physical GPU/audio measurements.
func TestPlaybackCompare(t *testing.T) {
	fixture := os.Getenv("MEDIA_COMPARE_FIXTURE")
	if fixture == "" {
		t.Skip("set MEDIA_COMPARE_FIXTURE to generated marker fixture")
	}
	st, err := os.Stat(fixture)
	if err != nil || !st.Mode().IsRegular() {
		t.Fatalf("fixture: %v", err)
	}
	d := t.TempDir()
	before := matrixRSS()
	cpu0 := matrixCPUTicks()
	begin := time.Now()
	a, tt, _ := matrixOpen(t, d, fixture)
	matrixWait(t, a, tt, 8*time.Second, "first actual red frame", func() bool { return matrixMarker(tt) == 0 })
	first := time.Since(begin)
	if dur := a.p.Duration(); dur < 29500*time.Millisecond || dur > 30500*time.Millisecond {
		t.Fatalf("unexpected duration %v", dur)
	}
	peak := matrixRSS()
	var seeks []time.Duration
	var positionDeltas []float64
	cycleStart := time.Now()
	mode := os.Getenv("MEDIA_COMPARE_MODE")
	if mode == "" {
		mode = "playing"
	}
	for i := 0; i < 20; i++ {
		target := time.Duration((10+i*8)%24)*time.Second + 500*time.Millisecond
		if mode == "paused" {
			seeks = append(seeks, matrixSeek(t, a, tt, target))
			a.p.Play()
		} else {
			start := time.Now()
			a.p.Seek(target)
			matrixWait(t, a, tt, 4*time.Second, "playing seek", func() bool {
				d := a.p.Position() - target
				return d >= -250*time.Millisecond && d <= 1250*time.Millisecond && matrixMarker(tt) == int(target/(2*time.Second))%3
			})
			seeks = append(seeks, time.Since(start))
			positionDeltas = append(positionDeltas, float64(a.p.Position()-target)/float64(time.Millisecond))
		}
		matrixWait(t, a, tt, 3*time.Second, "resume after seek", func() bool { return a.p.Position() >= target+300*time.Millisecond })
		peak = max(peak, matrixRSS())
	}
	elapsed := time.Since(cycleStart)
	diag := playbackDiagnostics{}
	if p, ok := a.p.(diagnosticPlayer); ok {
		diag = p.Diagnostics()
	}
	a.stop()
	after := matrixRSS()
	sort.Slice(seeks, func(i, j int) bool { return seeks[i] < seeks[j] })
	ms := func(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
	res := map[string]any{"backend": os.Getenv("TONTON_BACKEND"), "fixture": filepath.Base(fixture), "first_actual_frame_ms": ms(first), "seek_cycles": len(seeks), "seek_mode": mode, "position_deltas_ms": positionDeltas, "playing_observation_window_ms": []int{-250, 1250}, "seek_p50_ms": ms((seeks[9] + seeks[10]) / 2), "seek_p95_ms": ms(seeks[18]), "seek_max_ms": ms(seeks[19]), "elapsed_cycles_s": elapsed.Seconds(), "rss_before_kib": before / 1024, "rss_peak_kib": peak / 1024, "rss_after_kib": after / 1024, "output": "Tonton MyGo headless UI 800x560; renderer described by diagnostics; no physical GPU/audio", "diagnostics": diag}
	if cpu1 := matrixCPUTicks(); cpu0 >= 0 && cpu1 >= cpu0 {
		if out, e := exec.Command("getconf", "CLK_TCK").Output(); e == nil {
			if hz, e := strconv.ParseFloat(strings.TrimSpace(string(out)), 64); e == nil && hz > 0 {
				res["process_cpu_s"] = float64(cpu1-cpu0) / hz
			}
		}
	}
	data, e := json.Marshal(res)
	if e != nil {
		t.Fatal(e)
	}
	t.Logf("COMPARISON %s", data)
}
