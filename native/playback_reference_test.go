//go:build linux && (amd64 || arm64)

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// A local .mp4 file is not authorization to follow an embedded HTTP URL.
// The test listens only on loopback and uses a generated non-musical fixture.
func TestAdvancedLocalReferencesDenied(t *testing.T) {
	advancedTest(t)
	d := t.TempDir()
	var requests atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.NotFound(w, r)
	}))
	defer srv.Close()
	for _, tc := range []struct{ name, body string }{
		{"disguised-m3u.mp4", "#EXTM3U\n" + srv.URL + "/video.mp4\n"},
		{"disguised-pls.mkv", "[playlist]\nNumberOfEntries=1\nFile1=" + srv.URL + "/video.mp4\nVersion=2\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(d, tc.name)
			if err := os.WriteFile(path, []byte(tc.body), 0600); err != nil {
				t.Fatal(err)
			}
			p, err := openAdvancedPlayback(path, false, "Off")
			if err != nil {
				t.Fatal(err)
			}
			p.Play()
			defer p.Close()
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) && p.Err() == nil && !p.Ended() && !p.Ready() {
				if requests.Load() != 0 {
					t.Fatal("local references triggered HTTP")
				}
				time.Sleep(25 * time.Millisecond)
			}
			if p.Ready() || requests.Load() != 0 {
				t.Fatal("disguised playlist was followed")
			}
			if p.Err() == nil && !p.Ended() {
				t.Fatal("local reference did not terminate")
			}
		})
	}
}

// Explicit HTTP remains functional. Bytes/range serving here is loopback,
// separate from the local-reference refusal test.
func TestAdvancedExplicitHTTPPlayback(t *testing.T) {
	advancedTest(t)
	d := t.TempDir()
	path := matrixFixture(t, d, matrixCases[0], "320x180", 8)
	var requests atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.ServeFile(w, r, path)
	}))
	defer srv.Close()
	a := newApp(d)
	defer a.stop()
	if !a.openVideo(srv.URL+"/video.mp4", srv.URL+"/video.mp4") {
		t.Fatal(a.notice)
	}
	tt := ui.NewTester(a.view, 800, 560)
	matrixWait(t, a, tt, 8*time.Second, "HTTP decoded marker", func() bool { return a.loaded && matrixMarker(tt) == 0 })
	if requests.Load() == 0 {
		t.Fatal("no explicit HTTP request")
	}
	matrixSeek(t, a, tt, 5250*time.Millisecond)
}

func TestAdvancedHTTPHLSPlayback(t *testing.T) {
	advancedTest(t)
	d := t.TempDir()
	path := matrixFixture(t, d, matrixCases[0], "320x180", 12)
	playlist := filepath.Join(d, "stream.m3u8")
	if b, e := exec.Command("ffmpeg", "-nostdin", "-loglevel", "error", "-i", path, "-map", "0", "-c", "copy", "-f", "hls", "-hls_time", "2", "-hls_list_size", "0", "-hls_segment_filename", filepath.Join(d, "segment-%02d.ts"), playlist).CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	var segments atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if filepath.Ext(r.URL.Path) == ".ts" {
			segments.Add(1)
		}
		http.FileServer(http.Dir(d)).ServeHTTP(w, r)
	}))
	defer srv.Close()
	a := newApp(d)
	defer a.stop()
	if !a.openVideo(srv.URL+"/stream.m3u8", srv.URL+"/stream.m3u8") {
		t.Fatal(a.notice)
	}
	tt := ui.NewTester(a.view, 800, 560)
	matrixWait(t, a, tt, 10*time.Second, "actual HLS first decoded marker", func() bool { return a.loaded && matrixMarker(tt) == 0 })
	if segments.Load() == 0 {
		t.Fatal("no HLS media segment requested")
	}
	matrixSeek(t, a, tt, 5250*time.Millisecond)
	matrixSeek(t, a, tt, 2500*time.Millisecond)
}
func TestAdvancedRemoteLocalReferencesDenied(t *testing.T) {
	advancedTest(t)
	d := t.TempDir()
	local := matrixFixture(t, d, matrixCases[0], "320x180", 8)
	fileURL := (&url.URL{Scheme: "file", Path: local}).String()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/remote-playlist.m3u":
			w.Header().Set("Content-Type", "audio/x-mpegurl")
			_, _ = w.Write([]byte("#EXTM3U\n" + fileURL + "\n"))
		case "/remote-redirect.mp4":
			http.Redirect(w, r, fileURL, http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	for _, name := range []string{"remote-playlist.m3u", "remote-redirect.mp4"} {
		t.Run(name, func(t *testing.T) {
			p, e := openAdvancedPlayback(srv.URL+"/"+name, true, "Off")
			if e != nil {
				t.Fatal(e)
			}
			defer p.Close()
			p.Play()
			deadline := time.Now().Add(8 * time.Second)
			for time.Now().Before(deadline) && p.Err() == nil && !p.Ended() && !p.Ready() {
				time.Sleep(25 * time.Millisecond)
			}
			if p.Ready() {
				t.Fatal("remote reference reached a local file")
			}
			if p.Err() == nil && !p.Ended() {
				t.Fatal("remote reference did not terminate")
			}
		})
	}
}

// An interrupted private HLS source must show only the backend's actual
// cache wait, respect manual pause, then recover the same decoded stream.
func TestAdvancedHTTPBufferingRecovery(t *testing.T) {
	advancedTest(t)
	d := t.TempDir()
	path := matrixFixture(t, d, matrixCases[0], "320x180", 20)
	playlist := filepath.Join(d, "stream.m3u8")
	if b, e := exec.Command("ffmpeg", "-nostdin", "-loglevel", "error", "-i", path, "-map", "0", "-c", "copy", "-f", "hls", "-hls_time", "2", "-hls_list_size", "0", "-hls_segment_filename", filepath.Join(d, "segment-%02d.ts"), playlist).CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	release := make(chan struct{})
	var released sync.Once
	unblock := func() { released.Do(func() { close(release) }) }
	var blocked atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var n int
		if _, e := fmt.Sscanf(filepath.Base(r.URL.Path), "segment-%02d.ts", &n); e == nil && n >= 3 {
			blocked.Add(1)
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		http.FileServer(http.Dir(d)).ServeHTTP(w, r)
	}))
	defer server.Close()
	defer unblock()
	a := newApp(d)
	defer a.stop()
	if !a.openVideo(server.URL+"/stream.m3u8", server.URL+"/stream.m3u8") {
		t.Fatal(a.notice)
	}
	tt := ui.NewTester(a.view, 800, 560)
	p, ok := a.p.(bufferingPlayer)
	if !ok {
		t.Fatal("actual buffering state not exposed")
	}
	matrixWait(t, a, tt, 10*time.Second, "first real HLS picture", func() bool { return a.loaded && matrixMarker(tt) == 0 })
	matrixWait(t, a, tt, 12*time.Second, "actual cache pause while next segments withheld", func() bool {
		waiting, _ := p.Buffering()
		return blocked.Load() > 0 && waiting && strings.Contains(strings.Join(tt.Texts(), " "), "Buffering")
	})
	waiting, percent := p.Buffering()
	t.Logf("native cache pause=%v fill=%d%% clock=%v blocked requests=%d", waiting, percent, a.p.Position(), blocked.Load())
	// Pause is the user's choice, not a cache state. Resume then release the
	// private server; no new player or reconnection command is needed.
	original := a.p
	tt.Key(0, ui.KeySpace)
	matrixWait(t, a, tt, 3*time.Second, "manual pause hides cache indicator", func() bool {
		waiting, _ := p.Buffering()
		return !a.p.Playing() && !waiting && !strings.Contains(strings.Join(tt.Texts(), " "), "Buffering")
	})
	tt.Key(0, ui.KeySpace)
	stalled := a.p.Position()
	unblock()
	matrixWait(t, a, tt, 10*time.Second, "same decoder recovers actual playback", func() bool {
		waiting, _ := p.Buffering()
		return a.p == original && a.p.Playing() && !waiting && a.p.Position() > stalled+500*time.Millisecond && matrixMarker(tt) >= 0
	})
	matrixSeek(t, a, tt, 10250*time.Millisecond)
}

func TestAdvancedExplicitStreamRetryIsSessionOnly(t *testing.T) {
	advancedTest(t)
	testExplicitStreamRetryIsSessionOnly(t)
}

func TestSystemExplicitStreamRetryIsSessionOnly(t *testing.T) {
	matrixEnabled(t, "MEDIA")
	t.Setenv("TONTON_BACKEND", "system")
	// The only server is this disposable loopback fixture. Do not let
	// GIO/libsoup route its test traffic through an inherited web proxy.
	for _, key := range []string{"http_proxy", "https_proxy", "all_proxy", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY"} {
		t.Setenv(key, "")
	}
	t.Setenv("NO_PROXY", "127.0.0.1,localhost")
	t.Setenv("no_proxy", "127.0.0.1,localhost")
	testExplicitStreamRetryIsSessionOnly(t)
}

func testExplicitStreamRetryIsSessionOnly(t *testing.T) {
	t.Helper()
	d := t.TempDir()
	source := matrixFixture(t, d, matrixCases[0], "320x180", 12)
	path := filepath.Join(d, "faststart.mp4")
	if b, e := exec.Command("ffmpeg", "-nostdin", "-loglevel", "error", "-i", source, "-c", "copy", "-movflags", "+faststart", path).CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	var available atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !available.Load() {
			w.Header().Set("Connection", "close")
			http.Error(w, "synthetic unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		t.Logf("private stream request method=%s range=%q", r.Method, r.Header.Get("Range"))
		http.ServeFile(w, r, path)
	}))
	defer server.Close()
	address := server.URL + "/video.mp4?private=synthetic-token"
	a := newApp(d)
	defer a.stop()
	a.play(address)
	tt := ui.NewTester(a.view, 1000, 720)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) && a.p != nil {
		tt.Advance(20 * time.Millisecond)
		time.Sleep(20 * time.Millisecond)
	}
	tt.Frame()
	if a.p != nil || a.retryStream != address || a.activeStream != "" || !strings.Contains(a.notice, "Stream unavailable") {
		t.Fatal("failed remote stream did not provide session-only retry")
	}
	if strings.Contains(strings.Join(tt.Texts(), " "), "synthetic-token") {
		t.Fatal("private URL shown in notice")
	}
	available.Store(true)
	if e := tt.Click("Retry stream"); e != nil {
		t.Fatal(e)
	}
	matrixWait(t, a, tt, 8*time.Second, "actual retried stream decoded", func() bool { return a.loaded && matrixMarker(tt) == 0 })
	if a.retryStream != "" || a.activeStream != address || len(a.Recent) != 0 || len(a.Files) != 0 {
		t.Fatal("stream retry was not session-only")
	}
	a.save()
	data, e := os.ReadFile(filepath.Join(d, statePrimary))
	if e != nil {
		t.Fatal(e)
	}
	if strings.Contains(string(data), "synthetic-token") || strings.Contains(string(data), server.URL) {
		t.Fatal("stream address was persisted")
	}
}
