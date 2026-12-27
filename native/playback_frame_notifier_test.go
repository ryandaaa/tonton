//go:build linux && (amd64 || arm64)

package main

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestAdvancedFrameNotifierLifecycle(t *testing.T) {
	advancedTest(t)
	d := t.TempDir()
	a, tt, _ := matrixOpen(t, d, matrixFixture(t, d, matrixCases[0], "320x180", 14))
	p := a.p.(*mpvPlayer)
	var calls atomic.Uint64
	p.SetFrameNotifier(func() { calls.Add(1) })
	waitAdvanced(t, a, tt, "asynchronous new-frame notices", func() bool { return calls.Load() >= 5 })
	p.SetSurfaceHidden(true)
	time.Sleep(200 * time.Millisecond)
	before := p.Position()
	hiddenCalls := calls.Load()
	time.Sleep(750 * time.Millisecond)
	if calls.Load() != hiddenCalls {
		t.Fatal("invalidation continued while native window was hidden")
	}
	if p.Position() < before+300*time.Millisecond || p.hiddenSkipped.Load() == 0 {
		t.Fatal("hidden decoder did not keep playing")
	}
	p.SetSurfaceHidden(false)
	waitAdvanced(t, a, tt, "visible frame notices resumed", func() bool { return calls.Load() > hiddenCalls+2 && !p.staleSurface.Load() })
	p.Pause()
	p.Seek(5250 * time.Millisecond)
	waitAdvanced(t, a, tt, "paused seek real frame even without polling", func() bool { return p.Position() > 5*time.Second && matrixMarker(tt) == 2 })
	a.stop()
	select {
	case <-p.done:
	case <-time.After(4 * time.Second):
		t.Fatal("decoder did not close")
	}
	last := calls.Load()
	time.Sleep(100 * time.Millisecond)
	if calls.Load() != last {
		t.Fatal("notifications after decoder teardown")
	}
}
