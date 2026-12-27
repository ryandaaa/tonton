package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

type transactionFixturePlayer struct{ closed bool }

func (*transactionFixturePlayer) Play()                   {}
func (*transactionFixturePlayer) Pause()                  {}
func (*transactionFixturePlayer) Playing() bool           { return true }
func (*transactionFixturePlayer) Ended() bool             { return false }
func (*transactionFixturePlayer) Ready() bool             { return true }
func (*transactionFixturePlayer) Size() (int, int)        { return 320, 180 }
func (*transactionFixturePlayer) Err() error              { return nil }
func (*transactionFixturePlayer) Duration() time.Duration { return time.Minute }
func (*transactionFixturePlayer) Position() time.Duration { return time.Second }
func (*transactionFixturePlayer) Seek(time.Duration)      {}
func (*transactionFixturePlayer) SetRate(float64)         {}
func (*transactionFixturePlayer) SetVolume(float64)       {}
func (p *transactionFixturePlayer) Close()                { p.closed = true }
func (*transactionFixturePlayer) Surface(c *ui.Context, w, h float32) ui.Element {
	return ui.Row(c).Size(w, h)
}
func TestOpenValidationKeepsCurrentPlayback016(t *testing.T) {
	a := newApp(t.TempDir())
	p := &transactionFixturePlayer{}
	a.p = p
	a.now = "current-file"
	a.loaded = true
	a.queue = []string{"next"}
	for _, next := range []string{filepath.Join(a.dir, "missing.mp4"), "https://user:pass@example.invalid/remote.mp4", "http:///no-host"} {
		if a.openVideo(next, next) {
			t.Fatal("invalid source accepted")
		}
		if a.p != p || p.closed || a.now != "current-file" || len(a.queue) != 1 || a.notice == "" {
			t.Fatal("preflight disturbed current playback")
		}
	}
}
