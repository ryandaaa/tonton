package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Run with MEDIA_MATRIX=1. Encoders and decoders must be installed.
func TestPlaybackMatrix(t *testing.T) {
	if os.Getenv("MEDIA_MATRIX") == "" {
		t.Skip("set MEDIA_MATRIX=1")
	}
	cases := []struct{ name, codec, pixel string }{
		{"h264", "libx264", "yuv420p"},
		{"hevc10", "libx265", "yuv420p10le"},
		{"vp9", "libvpx-vp9", "yuv420p"},
		{"av1", "libaom-av1", "yuv420p"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := t.TempDir()
			path := filepath.Join(d, tc.name+".mkv")
			args := []string{"-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=160x90:rate=12", "-t", "8", "-pix_fmt", tc.pixel, "-c:v", tc.codec}
			switch tc.codec {
			case "libx265":
				args = append(args, "-x265-params", "pools=1:frame-threads=1:log-level=error")
			case "libaom-av1":
				args = append(args, "-cpu-used", "8", "-threads", "2")
			case "libvpx-vp9":
				args = append(args, "-deadline", "realtime", "-cpu-used", "8")
			}
			args = append(args, path)
			if output, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
				t.Fatalf("encode %s: %v %s", tc.codec, err, output)
			}
			a := newApp(d)
			a.items[path] = identify(path)
			a.play(path)
			if a.p == nil {
				t.Fatal(a.notice)
			}
			defer a.stop()
			tt := ui.NewTester(a.view, 800, 560)
			for i := 0; i < 150 && !a.loaded; i++ {
				tt.Advance(5 * time.Millisecond)
				time.Sleep(20 * time.Millisecond)
				if a.p == nil {
					t.Fatal(a.notice)
				}
			}
			if !a.loaded {
				t.Fatal("video did not load")
			}
			a.p.Pause()
			a.p.Seek(4 * time.Second)
			for i := 0; i < 100; i++ {
				tt.Advance(5 * time.Millisecond)
				time.Sleep(20 * time.Millisecond)
				if a.p == nil {
					t.Fatal(a.notice)
				}
				pos := a.p.Position()
				if pos > 3700*time.Millisecond && pos < 4300*time.Millisecond {
					return
				}
			}
			t.Fatalf("seek did not land: %v", a.p.Position())
		})
	}
}
