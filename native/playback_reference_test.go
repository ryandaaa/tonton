//go:build linux && (amd64 || arm64)

package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
