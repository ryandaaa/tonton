//go:build linux && (amd64 || arm64)

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Keep references to every retired network decoder. Replacing unresponsive
// URLs must cancel each request and release each native frame pool rather
// than letting stale completion interfere with a fresh local video.
func TestAdvancedRepeatedStalledStreams(t *testing.T) {
	advancedTest(t)
	d := t.TempDir()
	local := matrixFixture(t, d, matrixCases[0], "320x180", 8)
	started := make(chan string, 32)
	release := make(chan struct{})
	var active, retired atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		active.Add(1)
		defer active.Add(-1)
		select {
		case started <- r.URL.Path:
		default:
		}
		select {
		case <-r.Context().Done():
			retired.Add(1)
		case <-release:
			http.Error(w, "test finished", http.StatusServiceUnavailable)
		}
	}))
	defer server.Close()
	defer close(release)
	a := newApp(d)
	defer a.stop()
	tt := ui.NewTester(a.view, 800, 560)
	var players []*mpvPlayer
	var maxSwitch time.Duration
	const cycles = 8
	for i := 0; i < cycles; i++ {
		path := fmt.Sprintf("/stalled-%d.mp4", i)
		start := time.Now()
		a.play(server.URL + path)
		// Direct test calls do not originate from a native input event.
		// Rebuild the headless view explicitly, as a real window does.
		tt.Frame()
		maxSwitch = max(maxSwitch, time.Since(start))
		p, ok := a.p.(*mpvPlayer)
		if !ok || p == nil {
			t.Fatalf("cycle %d no advanced player: %s", i, a.notice)
		}
		players = append(players, p)
		deadline := time.After(7 * time.Second)
	wait:
		for {
			select {
			case seen := <-started:
				if seen == path {
					break wait
				}
			case <-deadline:
				t.Fatalf("cycle %d no request observed", i)
			}
		}
		if i > 0 {
			select {
			case <-players[i-1].ClosedDone():
			case <-time.After(8 * time.Second):
				t.Fatalf("cycle %d previous native decoder did not retire", i)
			}
		}
	}
	a.play(local)
	tt.Frame()
	if a.now != local || a.p == nil {
		t.Fatal("local reopen failed", a.notice)
	}
	matrixWait(t, a, tt, 8*time.Second, "actual local video after network replacement", func() bool { return a.loaded && matrixMarker(tt) >= 0 })
	matrixSeek(t, a, tt, 2500*time.Millisecond)
	for i, p := range players {
		select {
		case <-p.ClosedDone():
		case <-time.After(8 * time.Second):
			t.Fatalf("retired decoder %d did not close", i)
		}
		p.frameMu.Lock()
		stale := p.latest != nil || p.displayed != nil || len(p.freeFrames) > 0 || p.freeFrameBytes != 0
		p.frameMu.Unlock()
		if stale || p.bitmap != nil {
			t.Fatalf("retired decoder %d kept frame storage", i)
		}
	}
	end := time.Now().Add(3 * time.Second)
	for active.Load() > 0 && time.Now().Before(end) {
		time.Sleep(15 * time.Millisecond)
	}
	if active.Load() != 0 || retired.Load() < cycles {
		t.Fatalf("network requests retained: active=%d retired=%d", active.Load(), retired.Load())
	}
	if maxSwitch > 2*time.Second || a.retryStream != "" || a.activeStream != "" || a.now != local {
		t.Fatalf("bad replacement state or blocking switch: %v", maxSwitch)
	}
	t.Logf("%d unresponsive streams retired, %d actual HTTP cancellations, maximum switch %v; local rendered marker and old frame pools verified", cycles, retired.Load(), maxSwitch)
}
