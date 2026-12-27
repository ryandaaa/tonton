package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// An explicitly enabled gate, not a skip-as-success codec probe. Fixtures are
// generated test patterns and silence only; the installed decoders must work.
type matrixCase struct {
	name, ext, codec, pixel, audio string
	extraAudio, ass                bool
}

var matrixCases = []matrixCase{
	{"h264-aac-mp4", "mp4", "libx264", "yuv420p", "aac", false, false},
	{"hevc8", "mkv", "libx265", "yuv420p", "", false, false},
	{"hevc10", "mkv", "libx265", "yuv420p10le", "", false, false},
	{"vp9-opus", "webm", "libvpx-vp9", "yuv420p", "libopus", false, false},
	{"av1", "mkv", "libaom-av1", "yuv420p", "", false, false},
	{"mkv-ass-multichannel", "mkv", "libx264", "yuv420p", "ac3", true, true},
	{"mpeg2-transport-stream", "ts", "mpeg2video", "yuv420p", "mp2", false, false},
	{"wmv-asf", "wmv", "wmv2", "yuv420p", "wmav2", false, false},
	{"flv-avc", "flv", "libx264", "yuv420p", "aac", false, false},
	{"avi-mpeg4", "avi", "mpeg4", "yuv420p", "libmp3lame", false, false},
}

func matrixEnabled(t *testing.T, env string) {
	t.Helper()
	if os.Getenv(env) == "" {
		t.Skip("set " + env + "=1")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Fatalf("explicit media gate requires ffmpeg: %v", err)
	}
}
func matrixFixture(t *testing.T, d string, tc matrixCase, size string, seconds int) string {
	t.Helper()
	path := filepath.Join(d, tc.name+"."+tc.ext)
	args := []string{"-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=" + size + ":rate=24"}
	if tc.audio != "" {
		layout := "stereo"
		if tc.extraAudio {
			layout = "5.1"
		}
		args = append(args, "-f", "lavfi", "-i", "anullsrc=r=48000:cl="+layout)
	}
	if tc.extraAudio {
		args = append(args, "-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo")
	}
	if tc.ass {
		sub := filepath.Join(d, "fixture.ass")
		if err := os.WriteFile(sub, []byte("[Script Info]\nScriptType: v4.00+\nPlayResX: 320\nPlayResY: 180\n[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\nStyle: Default,DejaVu Sans,20,&H00FFFFFF,&H000000FF,&H00000000,&H00000000,0,0,0,0,100,100,0,0,1,1,0,2,8,8,8,1\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\nDialogue: 0,0:00:01.00,0:00:07.00,Default,,0,0,0,,Synthetic test marker\n"), 0600); err != nil {
			t.Fatal(err)
		}
		args = append(args, "-i", sub)
	}
	args = append(args, "-map", "0:v:0")
	if tc.audio != "" {
		args = append(args, "-map", "1:a:0", "-c:a", tc.audio)
	}
	if tc.extraAudio {
		args = append(args, "-map", "2:a:0", "-metadata:s:a:0", "language=eng", "-metadata:s:a:1", "language=ind")
	}
	if tc.ass {
		args = append(args, "-map", "3:s:0", "-c:s", "ass", "-metadata:s:s:0", "language=eng")
	}
	// A deterministic large center patch changes every two seconds. The
	// headless renderer must show the correct actual frame, not simply
	// echo the requested seek position while the native engine seeks.
	marker := "drawbox=x=iw*0.4:y=ih*0.4:w=iw*0.2:h=ih*0.2:color=red:t=fill:enable='eq(mod(floor(t/2),3),0)',drawbox=x=iw*0.4:y=ih*0.4:w=iw*0.2:h=ih*0.2:color=green:t=fill:enable='eq(mod(floor(t/2),3),1)',drawbox=x=iw*0.4:y=ih*0.4:w=iw*0.2:h=ih*0.2:color=blue:t=fill:enable='eq(mod(floor(t/2),3),2)'"
	args = append(args, "-vf", marker, "-t", strconv.Itoa(seconds), "-pix_fmt", tc.pixel, "-c:v", tc.codec, "-threads", "2", "-g", "48")
	switch tc.codec {
	case "libx264":
		args = append(args, "-preset", "ultrafast")
	case "libx265":
		args = append(args, "-preset", "ultrafast", "-x265-params", "pools=1:frame-threads=1:log-level=error")
	case "libaom-av1":
		args = append(args, "-cpu-used", "8")
	case "libvpx-vp9":
		args = append(args, "-deadline", "realtime", "-cpu-used", "8")
	}
	args = append(args, path)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if output, err := exec.CommandContext(ctx, "ffmpeg", args...).CombinedOutput(); err != nil {
		t.Fatalf("encode %s: %v %s", tc.name, err, output)
	}
	return path
}

func matrixWait(t *testing.T, a *app, tt *ui.Tester, bound time.Duration, label string, done func() bool) time.Duration {
	t.Helper()
	start := time.Now()
	for time.Since(start) < bound {
		tt.Advance(10 * time.Millisecond)
		if a.p == nil {
			t.Fatalf("%s: player closed: %s", label, a.notice)
		}
		if err := a.p.Err(); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		if done() {
			return time.Since(start)
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("%s exceeded %v (position %v, notice %q)", label, bound, a.p.Position(), a.notice)
	return 0
}

func matrixOpen(t *testing.T, d, path string) (*app, *ui.Tester, time.Duration) {
	t.Helper()
	a := newApp(d)
	t.Cleanup(a.stop)
	a.items[path] = identify(path)
	start := time.Now()
	a.play(path)
	if a.p == nil {
		t.Fatalf("open: %s", a.notice)
	}
	tt := ui.NewTester(a.view, 800, 560)
	matrixWait(t, a, tt, 8*time.Second, "first picture", func() bool {
		w, h := a.p.Size()
		return a.loaded && a.p.Ready() && w > 0 && h > 0
	})
	return a, tt, time.Since(start)
}

// The marker fills the center of the video and the app HUD is confined to
// the edges. Average a center patch of rendered pixels to avoid color-space
// conversion rounding and an isolated UI overlay pixel.
func matrixMarker(tt *ui.Tester) int {
	img := tt.Image()
	if img == nil {
		return -1
	}
	b := img.Bounds()
	x, y := (b.Min.X+b.Max.X)/2, (b.Min.Y+b.Max.Y)/2
	var rgb [3]int
	for dy := -12; dy <= 12; dy++ {
		for dx := -12; dx <= 12; dx++ {
			p := img.RGBAAt(x+dx, y+dy)
			rgb[0] += int(p.R)
			rgb[1] += int(p.G)
			rgb[2] += int(p.B)
		}
	}
	for i, n := range rgb {
		if n > 60*625 && n > 2*rgb[(i+1)%3] && n > 2*rgb[(i+2)%3] {
			return i
		}
	}
	return -1
}

func matrixSeek(t *testing.T, a *app, tt *ui.Tester, target time.Duration) time.Duration {
	t.Helper()
	a.p.Pause()
	a.p.Seek(target)
	elapsed := matrixWait(t, a, tt, 4*time.Second, fmt.Sprintf("seek to %v", target), func() bool {
		d := a.p.Position() - target
		return d >= -250*time.Millisecond && d <= 250*time.Millisecond && matrixMarker(tt) == int(target/(2*time.Second))%3
	})
	return elapsed
}

func TestPlaybackMatrix(t *testing.T) {
	matrixEnabled(t, "MEDIA_MATRIX")
	for _, tc := range matrixCases {
		t.Run(tc.name, func(t *testing.T) {
			d := t.TempDir()
			path := matrixFixture(t, d, tc, "320x180", 8)
			a, tt, first := matrixOpen(t, d, path)
			dur := a.p.Duration()
			if dur < 7600*time.Millisecond || dur > 8400*time.Millisecond {
				t.Fatalf("duration = %v", dur)
			}
			matrixWait(t, a, tt, 2*time.Second, "rendered red first marker", func() bool { return matrixMarker(tt) == 0 })
			start := a.p.Position()
			matrixWait(t, a, tt, 4*time.Second, "playing clock", func() bool { return a.p.Position() >= start+450*time.Millisecond })
			t.Logf("first picture=%v; duration=%v; forward seek=%v; backward seek=%v", first, dur, matrixSeek(t, a, tt, 5250*time.Millisecond), matrixSeek(t, a, tt, 2500*time.Millisecond))
		})
	}
}

func TestPlaybackMatrixMalformed(t *testing.T) {
	matrixEnabled(t, "MEDIA_MATRIX")
	for _, data := range []struct{ name, body string }{{"empty", ""}, {"junk", "not a video"}, {"truncated-mp4", "\x00\x00\x00\x20ftypisom"}} {
		t.Run(data.name, func(t *testing.T) {
			d := t.TempDir()
			path := filepath.Join(d, "bad.mp4")
			if err := os.WriteFile(path, []byte(data.body), 0600); err != nil {
				t.Fatal(err)
			}
			a := newApp(d)
			defer a.stop()
			a.items[path] = identify(path)
			a.play(path)
			tt := ui.NewTester(a.view, 800, 560)
			until := time.Now().Add(8 * time.Second)
			for time.Now().Before(until) {
				tt.Advance(10 * time.Millisecond)
				if a.p == nil {
					if a.notice == "" {
						t.Fatal("missing error notice")
					}
					t.Log(a.notice)
					return
				}
				if a.p.Ready() {
					t.Fatal("malformed file became playable")
				}
				time.Sleep(15 * time.Millisecond)
			}
			t.Fatal("malformed file never surfaced a terminal error")
		})
	}
}

// Optional bounded soak, sequential seeks and resumes at 720p. RSS measures the
// whole process (Go+C+renderer), not GPU memory or a physical display benchmark.
func matrixRSS() int64 {
	buf, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(buf), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && f[0] == "VmRSS:" {
			n, _ := strconv.ParseInt(f[1], 10, 64)
			return n * 1024
		}
	}
	return 0
}

// Process CPU time includes execution in native decoder threads. Linux
// reports it in clock ticks; no guessed conversion on other environments.
func matrixCPUTicks() int64 {
	buf, err := os.ReadFile("/proc/self/stat")
	if err != nil {
		return -1
	}
	tail := strings.LastIndex(string(buf), ")")
	if tail < 0 {
		return -1
	}
	f := strings.Fields(string(buf[tail+1:]))
	if len(f) < 13 {
		return -1
	}
	u, e := strconv.ParseInt(f[11], 10, 64)
	s, e2 := strconv.ParseInt(f[12], 10, 64)
	if e != nil || e2 != nil {
		return -1
	}
	return u + s
}

func TestPlaybackMatrixSoak(t *testing.T) {
	matrixEnabled(t, "MEDIA_SOAK")
	d := t.TempDir()
	size := "1280x720"
	if os.Getenv("MEDIA_SOAK_HD") == "1" {
		size = "1920x1080"
	}
	path := matrixFixture(t, d, matrixCases[0], size, 30)
	before := matrixRSS()
	cpuBefore := matrixCPUTicks()
	a, tt, first := matrixOpen(t, d, path)
	peak := matrixRSS()
	var seeks []time.Duration
	start := time.Now()
	for i := 0; i < 20; i++ {
		target := time.Duration(2+(i*8)%24)*time.Second + 500*time.Millisecond
		seeks = append(seeks, matrixSeek(t, a, tt, target))
		a.p.Play()
		matrixWait(t, a, tt, 3*time.Second, "resume after seek", func() bool { return a.p.Position() >= target+300*time.Millisecond })
		peak = max(peak, matrixRSS())
	}
	a.stop()
	after := matrixRSS()
	sort.Slice(seeks, func(i, j int) bool { return seeks[i] < seeks[j] })
	t.Logf("%s first picture=%v; 20 seek/resume cycles in %v; seek p50=%v p95=%v max=%v; process RSS before/peak/after=%d/%d/%d KiB", size, first, time.Since(start), seeks[len(seeks)/2], seeks[len(seeks)*95/100-1], seeks[len(seeks)-1], before/1024, peak/1024, after/1024)
	if cpuAfter := matrixCPUTicks(); cpuBefore >= 0 && cpuAfter >= cpuBefore {
		if out, err := exec.Command("getconf", "CLK_TCK").Output(); err == nil {
			if hz, e := strconv.ParseFloat(strings.TrimSpace(string(out)), 64); e == nil && hz > 0 {
				t.Logf("process CPU time including native decoder: %.3fs", float64(cpuAfter-cpuBefore)/hz)
			}
		}
	}
}
