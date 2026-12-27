//go:build linux && (amd64 || arm64)

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// A deliberately slow, seekable HTTP source. Use an original synthetic MP4
// with either front or tail index, not any live account or external service.
// Prove the first picture precedes the full download and a far seek requests
// a new byte range beyond that prefix, rather than waiting for all bytes.
type pacedRangeWriter struct {
	http.ResponseWriter
	ctx   context.Context
	bytes *atomic.Int64
}

func (w pacedRangeWriter) Write(b []byte) (int, error) {
	timer := time.NewTimer(8 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-w.ctx.Done():
		return 0, w.ctx.Err()
	case <-timer.C:
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes.Add(int64(n))
	return n, err
}

func byteRangeStart(value string) int64 {
	v, ok := strings.CutPrefix(value, "bytes=")
	if !ok {
		return -1
	}
	start, _, ok := strings.Cut(v, "-")
	if !ok || strings.Contains(v, ",") {
		return -1
	}
	n, err := strconv.ParseInt(start, 10, 64)
	if err != nil || n < 0 {
		return -1
	}
	return n
}

func TestAdvancedHTTPProgressiveRangeSeek(t *testing.T) {
	advancedTest(t)
	testHTTPProgressiveRangeSeek(t, false)
}

func TestAdvancedHTTPProgressiveTailIndex(t *testing.T) {
	advancedTest(t)
	testHTTPProgressiveRangeSeek(t, true)
}

func TestSystemHTTPProgressiveRangeSeek(t *testing.T) {
	systemProgressiveTest(t)
	testHTTPProgressiveRangeSeek(t, false)
}

func TestSystemHTTPProgressiveTailIndex(t *testing.T) {
	systemProgressiveTest(t)
	testHTTPProgressiveRangeSeek(t, true)
}

func systemProgressiveTest(t *testing.T) {
	t.Helper()
	matrixEnabled(t, "MEDIA")
	t.Setenv("TONTON_BACKEND", "system")
	// Loopback fixture only; avoid inherited proxies in this test.
	for _, key := range []string{"http_proxy", "https_proxy", "all_proxy", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY"} {
		t.Setenv(key, "")
	}
	t.Setenv("NO_PROXY", "127.0.0.1,localhost")
	t.Setenv("no_proxy", "127.0.0.1,localhost")
}

func testHTTPProgressiveRangeSeek(t *testing.T, tailIndex bool) {
	t.Helper()
	d := t.TempDir()
	path := filepath.Join(d, "progressive.mp4")
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	marker := "drawbox=x=iw*0.4:y=ih*0.4:w=iw*0.2:h=ih*0.2:color=red:t=fill:enable='eq(mod(floor(t/2),3),0)',drawbox=x=iw*0.4:y=ih*0.4:w=iw*0.2:h=ih*0.2:color=green:t=fill:enable='eq(mod(floor(t/2),3),1)',drawbox=x=iw*0.4:y=ih*0.4:w=iw*0.2:h=ih*0.2:color=blue:t=fill:enable='eq(mod(floor(t/2),3),2)'"
	args := []string{"-nostdin", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=960x540:rate=24",
		"-vf", marker, "-t", "30", "-c:v", "libx264", "-preset", "ultrafast", "-threads", "2",
		"-g", "48", "-pix_fmt", "yuv420p", "-b:v", "8M", "-minrate", "8M", "-maxrate", "8M", "-bufsize", "8M",
		"-x264-params", "nal-hrd=cbr:force-cfr=1"}
	if !tailIndex {
		args = append(args, "-movflags", "+faststart")
	}
	args = append(args, path)
	if b, err := exec.CommandContext(ctx, "ffmpeg", args...).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	total := st.Size()
	if total < 20<<20 {
		t.Fatalf("fixture too small: %d", total)
	}
	var sent, farStart, initialTail, requests atomic.Int64
	var seekIssued atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/progressive.mp4" {
			http.NotFound(w, r)
			return
		}
		requests.Add(1)
		start := byteRangeStart(r.Header.Get("Range"))
		if start > total/2 && seekIssued.Load() {
			farStart.Store(start)
		} else if start > total*9/10 && !seekIssued.Load() {
			initialTail.Store(start)
		}
		f, e := os.Open(path)
		if e != nil {
			http.Error(w, "fixture unavailable", http.StatusInternalServerError)
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeContent(pacedRangeWriter{w, r.Context(), &sent}, r, "progressive.mp4", st.ModTime(), f)
	}))
	defer server.Close()
	a := newApp(d)
	defer a.stop()
	address := server.URL + "/progressive.mp4"
	a.play(address)
	if a.p == nil {
		t.Fatal(a.notice)
	}
	tt := ui.NewTester(a.view, 800, 560)
	first := matrixWait(t, a, tt, 12*time.Second, "first progressive decoded marker", func() bool {
		return a.loaded && matrixMarker(tt) == 0
	})
	prefix := sent.Load()
	if prefix >= total/2 {
		t.Fatalf("first picture did not precede sufficient partial download: sent=%d total=%d", prefix, total)
	}
	if tailIndex && initialTail.Load() == 0 {
		t.Fatal("tail-index MP4 did not request its remote end before first picture")
	}
	if !tailIndex && initialTail.Load() != 0 {
		t.Fatal("unexpected tail request for fast-start MP4")
	}
	// 24.25s lands on red; deliberately choose 22.25s (blue), which cannot
	// be confused with the first red picture. Require an actual new range.
	target := 22250 * time.Millisecond
	a.p.Pause()
	seekIssued.Store(true)
	a.p.Seek(target)
	seek := matrixWait(t, a, tt, 10*time.Second, "far progressive byte-range seek and decoded marker", func() bool {
		d := a.p.Position() - target
		return d >= -250*time.Millisecond && d <= 250*time.Millisecond && matrixMarker(tt) == 2 && farStart.Load() > total/2
	})
	matrixSeek(t, a, tt, 2500*time.Millisecond)
	t.Logf("progressive tail_index=%v first=%v prefix=%d/%d bytes; initial_tail=%d; far seek=%v range=%d; total requested=%d bytes across %d HTTP requests", tailIndex, first, prefix, total, initialTail.Load(), seek, farStart.Load(), sent.Load(), requests.Load())
}

// An unresponsive source must not block the UI or keep the previous
// decoder alive when the user closes it and immediately opens a local file.
func TestAdvancedHTTPStalledOpenClose(t *testing.T) {
	advancedTest(t)
	d := t.TempDir()
	local := matrixFixture(t, d, matrixCases[0], "320x180", 8)
	started := make(chan struct{})
	cancelled := make(chan struct{})
	release := make(chan struct{})
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		first := requests.Add(1) == 1
		if first {
			close(started)
		}
		select {
		case <-r.Context().Done():
			if first {
				close(cancelled)
			}
		case <-release:
			http.Error(w, "test finished", http.StatusServiceUnavailable)
		}
	}))
	defer server.Close()
	defer close(release)
	a := newApp(d)
	defer a.stop()
	a.play(server.URL + "/stalled.mp4")
	old, ok := a.p.(*mpvPlayer)
	if !ok {
		t.Fatal("missing Advanced stream player", a.notice)
	}
	tt := ui.NewTester(a.view, 800, 560)
	select {
	case <-started:
	case <-time.After(6 * time.Second):
		t.Fatal("stream never requested")
	}
	before := time.Now()
	a.stop()
	elapsed := time.Since(before)
	if elapsed > time.Second || a.p != nil || a.activeStream != "" {
		t.Fatalf("stream stop blocked or retained active source: %v", elapsed)
	}
	a.play(local)
	if a.p == nil || a.p == old || a.now != local {
		t.Fatal("local reopen failed", a.notice)
	}
	matrixWait(t, a, tt, 8*time.Second, "new local decoder after stalled stream", func() bool {
		return a.loaded && matrixMarker(tt) == 0
	})
	select {
	case <-old.ClosedDone():
	case <-time.After(12 * time.Second):
		t.Fatal("old network decoder did not finish retirement")
	}
	select {
	case <-cancelled:
	case <-time.After(3 * time.Second):
		t.Fatal("retired network request was not cancelled")
	}
	if a.p == nil || a.now != local || a.retryStream != "" {
		t.Fatal("retired network decoder affected new local playback")
	}
	t.Logf("stalled source stop returned in %v, old native decoder and HTTP request retired; local decoded marker verified", elapsed)
}
