package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPlaybackFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "video.mkv")
	msg, retry := playbackFailure(path, errors.New("decoder"))
	if retry || !strings.Contains(msg, "not found") {
		t.Fatal(msg, retry)
	}
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	msg, retry = playbackFailure(path, errors.New("missing decoder"))
	if !retry || !strings.Contains(msg, "decoder") {
		t.Fatal(msg, retry)
	}
	msg, retry = playbackFailure("", errors.New("bad network"))
	if retry || !strings.Contains(msg, "Stream") {
		t.Fatal(msg, retry)
	}
}

func TestCompatibilityFailureCategories(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.mkv")
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		input, want string
		retry       bool
	}{
		{"permission denied", "permission denied", false},
		{"audio device failed", "output failed", false},
		{"invalid data found", "damaged", false},
		{"unsupported codec", "decoder", true},
		{"unexpected error", "Compatibility", true},
	} {
		msg, retry := playbackFailure(path, errors.New(tc.input))
		if !strings.Contains(strings.ToLower(msg), strings.ToLower(tc.want)) || retry != tc.retry {
			t.Fatal(tc, msg, retry)
		}
	}
	if msg, retry := playbackFailure(filepath.Dir(path), errors.New("codec")); retry || !strings.Contains(msg, "regular") {
		t.Fatal(msg, retry)
	}
}

func TestFFmpegActualProgressParser(t *testing.T) {
	var p ffmpegProgress
	p.Write([]byte("frame=2\nout_time_"))
	p.Write([]byte("us=1250000\nprogress=continue\n"))
	if p.duration() != 1250*time.Millisecond || !strings.Contains(p.label("Preparing", 5), "25%") {
		t.Fatal(p.duration(), p.label("Preparing", 5))
	}
	p.Write([]byte("out_time_us=100\nout_time_us=N/A\n"))
	p.Write([]byte(strings.Repeat("x", 5000) + "\n"))
	p.Write([]byte("out_time_us=5000000\nprogress=end\n"))
	if p.duration() != 5*time.Second || !strings.Contains(p.label("Preparing", 5), "99%") || strings.Contains(p.label("Preparing", 0), "%") {
		t.Fatal(p.duration(), p.label("Preparing", 5))
	}
	var tail boundedFFmpegLog
	tail.Write([]byte(strings.Repeat("a", 20<<10)))
	tail.Write([]byte("latest"))
	if len(tail.text) != 16<<10 || !strings.HasSuffix(string(tail.text), "latest") {
		t.Fatal(len(tail.text))
	}
}

func TestCompatibilitySyntheticProgress(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("FFmpeg missing")
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "video.mkv")
	cmd := exec.Command("ffmpeg", "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=160x90:rate=12", "-t", "3", "-c:v", "ffv1", source)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v %s", err, b)
	}
	original, e := os.ReadFile(source)
	if e != nil {
		t.Fatal(e)
	}
	lease, e := createMediaTemp(dir, "video.webm")
	if e != nil {
		t.Fatal(e)
	}
	defer lease.release()
	var progress ffmpegProgress
	if e = compatibleProgress(t.Context(), source, lease.path, &progress); e != nil {
		t.Fatal(e)
	}
	if progress.duration() < 2*time.Second || !lease.validOutput() {
		t.Fatal("no measured output", progress.duration())
	}
	after, e := os.ReadFile(source)
	if e != nil || !bytes.Equal(original, after) {
		t.Fatal("original changed")
	}
	if _, e := exec.LookPath("ffprobe"); e == nil {
		b, e := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_name", "-of", "csv=p=0", lease.path).Output()
		if e != nil || !strings.Contains(string(b), "vp8") {
			t.Fatal(string(b), e)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if e := compatibleProgress(ctx, source, lease.path, &ffmpegProgress{}); !errors.Is(e, context.Canceled) {
		t.Fatal("expected cancellation", e)
	}
	if !lease.release() {
		t.Fatal("owned cleanup failed")
	}
	if _, e = os.Stat(lease.path); !os.IsNotExist(e) {
		t.Fatal("owned file survived", e)
	}
}

func TestCompatibilityNativeCancel(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("FFmpeg missing")
	}
	// Generate only a synthetic test pattern, no soundtrack or fetched assets.
	dir := t.TempDir()
	path := filepath.Join(dir, "cancel.mkv")
	cmd := exec.Command("ffmpeg", "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24", "-t", "20", "-c:v", "ffv1", path)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	a := newApp(dir)
	a.items[path] = film{Name: "Synthetic video", Seconds: 20}
	a.retry = path
	a.notice = "Temporary compatibility copy available."
	tt := ui.NewTester(a.view, 1000, 650)
	click := func(label string) {
		t.Helper()
		b, ok := tt.Find(label)
		if !ok {
			t.Fatal("control missing", label)
		}
		tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
		tt.Frame()
	}
	click("Compatibility copy")
	job := a.compatibilityJob
	if job == nil {
		t.Fatal("job not created")
	}
	t.Cleanup(func() { a.shutdownCompatibility(); a.stop() })
	// Wait for the actual subprocess progress; no fake progress injected.
	deadline := time.Now().Add(5 * time.Second)
	for (job.progress.duration() <= 0 || !strings.Contains(a.notice, "processed")) && a.compatibilityJob != nil && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		tt.Advance(100 * time.Millisecond)
		tt.Frame()
	}
	if a.compatibilityJob == nil || job.progress.duration() <= 0 {
		t.Fatal("conversion did not report real in-flight progress")
	}
	if !strings.Contains(a.notice, "processed") {
		t.Fatal("progress not reflected in UI", a.notice)
	}
	click("Cancel")
	deadline = time.Now().Add(5 * time.Second)
	for a.compatibilityJob != nil && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		tt.Advance(100 * time.Millisecond)
	}
	if a.compatibilityJob != nil || a.p != nil || a.retry != path || !strings.Contains(a.notice, "canceled") {
		t.Fatal("cancel did not settle", a.notice)
	}
	if _, e := os.Stat(job.lease.path); !os.IsNotExist(e) {
		t.Fatal("canceled copy survived", e)
	}
	if _, e := os.Stat(path); e != nil {
		t.Fatal("original removed", e)
	}
}

func TestStreamRetryAddressValidation(t *testing.T) {
	for _, address := range []string{"file:///tmp/example.mp4", "http:///bad", "https://user:pass@example.invalid/a", "not-a-url", "ftp://example.invalid/video"} {
		if streamRetryAddress(address) != "" {
			t.Fatalf("accepted unsupported retry URL %q", address)
		}
	}
	want := "https://example.invalid/video?key=local-test"
	if streamRetryAddress(want) != want {
		t.Fatal("explicit HTTPS address not retained exactly")
	}
	if msg, retry := playbackFailure(want, nil); retry || msg != "Stream unavailable. Check the address and connection." {
		t.Fatal("remote failure proposed local conversion or exposed address", msg)
	}
}
