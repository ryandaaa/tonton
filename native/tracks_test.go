package main

import (
	"context"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSubtitles(t *testing.T) {
	cues, err := parseSubtitles("\ufeffWEBVTT\r\n\r\nfirst\r\n00:01.000 --> 00:03.000 align:start\r\n<i>Hello</i>\r\nworld\r\n\r\n2\r\n00:00:02,000 --> 00:00:04,000\r\nAgain\r\n")
	if err != nil || len(cues) != 2 {
		t.Fatal(cues, err)
	}
	for _, tc := range []struct {
		at   time.Duration
		want string
	}{
		{0, ""}, {time.Second, "Hello\nworld"}, {2 * time.Second, "Hello\nworld\nAgain"},
		{3 * time.Second, "Again"}, {4 * time.Second, ""}, {1500 * time.Millisecond, "Hello\nworld"},
	} {
		if got := subtitleAt(cues, tc.at); got != tc.want {
			t.Errorf("%s: %q != %q", tc.at, got, tc.want)
		}
	}
	if _, err := parseSubtitles("bad --> timestamps"); err == nil {
		t.Fatal("accepted invalid subtitles")
	}
}

func TestExternalAudio(t *testing.T) {
	if os.Getenv("MEDIA") == "" {
		t.Skip()
	}
	d := t.TempDir()
	video, audio := filepath.Join(d, "video.mp4"), filepath.Join(d, "audio.wav")
	lease, err := createMediaTemp(d, "audio.mkv")
	if err != nil {
		t.Fatal(err)
	}
	defer lease.release()
	output := lease.path
	run := func(args ...string) {
		t.Helper()
		if b, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
			t.Fatal(string(b), err)
		}
	}
	if imagePath := os.Getenv("TONTON_SHOT_IMAGE"); os.Getenv("SHOTS") != "" && imagePath != "" {
		run("-loglevel", "error", "-loop", "1", "-i", imagePath, "-vf", "scale=640:360", "-r", "12", "-t", "90", "-c:v", "libx264", "-pix_fmt", "yuv420p", video)
	} else {
		duration := "8"
		if os.Getenv("SHOTS") != "" {
			duration = "90"
		}
		run("-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=160x90:rate=12", "-t", duration, "-c:v", "libx264", video)
	}
	run("-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=3", audio)
	if err := muxAudio(context.Background(), video, audio, output); err != nil {
		t.Fatal(err)
	}
	b, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_type", "-of", "csv=p=0", output).Output()
	if err != nil || !strings.Contains(string(b), "video") || !strings.Contains(string(b), "audio") {
		t.Fatal(string(b), err)
	}
	a := newApp(d)
	a.items[video] = film{Name: "Dune Part Two"}
	a.play(video)
	if a.p == nil {
		t.Fatal(a.notice)
	}
	defer a.stop()
	tt := ui.NewTester(a.view, 1024, 680)
	waitReady := func() {
		t.Helper()
		for i := 0; i < 100; i++ {
			tt.Advance(5 * time.Millisecond)
			time.Sleep(30 * time.Millisecond)
			if a.p == nil {
				t.Fatal(a.notice)
			}
			if a.loaded {
				return
			}
		}
		t.Fatal("player did not load")
	}
	waitReady()
	a.p.Pause()
	tt.Key(0, ui.KeyUp)
	if a.hud.text != "Volume: 80%" {
		t.Fatal("volume feedback", a.hud.text)
	}
	shotHUD := func(name string) {
		if os.Getenv("SHOTS") == "" {
			return
		}
		time.Sleep(220 * time.Millisecond)
		tt.Advance(200 * time.Millisecond)
		tt.Frame()
		f, err := os.Create("/mnt/data/tonton_0_1_3_" + name + ".png")
		if err != nil {
			t.Fatal(err)
		}
		if err = png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	shotHUD("volume")
	if a.Volume < .799 || a.Volume > .801 {
		t.Fatal("volume up", a.Volume)
	}
	tt.Key(0, ui.KeyDown)
	if a.Volume < .749 || a.Volume > .751 {
		t.Fatal("volume down", a.Volume)
	}
	if os.Getenv("SHOTS") != "" {
		a.p.Seek(60 * time.Second)
		for i := 0; i < 80 && a.p.Position() < 59*time.Second; i++ {
			tt.Advance(5 * time.Millisecond)
			time.Sleep(30 * time.Millisecond)
		}
	}
	tt.Key(0, ui.KeyRight)
	if !strings.Contains(a.hud.text, "[+") {
		t.Fatal("seek feedback", a.hud.text)
	}
	shotHUD("seek")
	a.p.Seek(2 * time.Second)
	time.Sleep(250 * time.Millisecond)
	a.cues = []subtitleCue{{time.Second, 3 * time.Second, "The desert stretches to the horizon."}}
	a.subtitlePath = "test.srt"
	if !a.replaceTrackOwned(video, output, audio, lease) {
		t.Fatal("owned audio replacement failed")
	}
	waitReady()
	if a.p.Playing() || a.audioPath != audio || a.subtitlePath != "test.srt" {
		t.Fatal("track state not preserved")
	}
	for i := 0; i < 50; i++ {
		tt.Advance(5 * time.Millisecond)
		time.Sleep(20 * time.Millisecond)
		if a.p.Position() > 1500*time.Millisecond {
			break
		}
	}
	if a.p.Position() < 1500*time.Millisecond {
		t.Fatal("position not preserved", a.p.Position())
	}
	tt.RightClickAt(760, 220)
	if !a.opened || a.menu != "Audio & subtitles" {
		t.Fatal("video context menu")
	}
	if os.Getenv("SHOTS") == "menu" {
		f, err := os.Create("/mnt/data/tonton_0_1_2_player.png")
		if err != nil {
			t.Fatal(err)
		}
		if err = png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	tt.Key(0, ui.KeyEscape)
	a.originalAudio()
	waitReady()
	if a.audioPath != "" {
		t.Fatal("original audio not restored")
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatal("temporary copy not removed", err)
	}
}

func TestSidecarAndSubtitleDelay(t *testing.T) {
	d := t.TempDir()
	video := filepath.Join(d, "film.mkv")
	subtitle := filepath.Join(d, "film.srt")
	if err := os.WriteFile(subtitle, []byte("1\n00:00:01,000 --> 00:00:03,000\nHello\n"), 0600); err != nil {
		t.Fatal(err)
	}
	a := newApp(d)
	a.loadSidecar(video)
	if a.subtitlePath != subtitle || subtitleAt(a.cues, 2*time.Second) != "Hello" {
		t.Fatal("sidecar not loaded")
	}
	a.subtitleDelay = time.Second
	if got := subtitleAt(a.cues, 1500*time.Millisecond-a.subtitleDelay); got != "" {
		t.Fatal("subtitle delay", got)
	}
	if got := subtitleAt(a.cues, 2500*time.Millisecond-a.subtitleDelay); got != "Hello" {
		t.Fatal("subtitle delay", got)
	}
	if err := a.loadSubtitle(filepath.Join(d, "missing.srt")); err == nil || a.subtitlePath != subtitle {
		t.Fatal("valid subtitle should remain selected")
	}
}
