//go:build linux

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/godbus/dbus/v5"
)

type desktopTestPlayer struct {
	position time.Duration
	playing  bool
}

func (p *desktopTestPlayer) Play()                   { p.playing = true }
func (p *desktopTestPlayer) Pause()                  { p.playing = false }
func (p *desktopTestPlayer) Playing() bool           { return p.playing }
func (p *desktopTestPlayer) Ended() bool             { return false }
func (p *desktopTestPlayer) Ready() bool             { return true }
func (p *desktopTestPlayer) Size() (int, int)        { return 320, 180 }
func (p *desktopTestPlayer) Err() error              { return nil }
func (p *desktopTestPlayer) Duration() time.Duration { return 60 * time.Second }
func (p *desktopTestPlayer) Position() time.Duration { return p.position }
func (p *desktopTestPlayer) Seek(d time.Duration)    { p.position = d }
func (p *desktopTestPlayer) SetRate(float64)         {}
func (p *desktopTestPlayer) SetVolume(float64)       {}
func (p *desktopTestPlayer) Close()                  {}
func (p *desktopTestPlayer) Surface(c *ui.Context, w, h float32) ui.Element {
	return ui.Column(c).Size(w, h)
}

func TestDesktopMediaProjectionAndCommands(t *testing.T) {
	a := newApp("")
	a.now = "/private/example/fictional.mp4"
	a.items[a.now] = film{Name: "Fictional video"}
	p := &desktopTestPlayer{position: 10 * time.Second, playing: true}
	a.p = p
	m := newDesktopMedia(a, func(fn func()) { fn() })
	defer m.cancel()
	s := m.project()
	meta := desktopPlayerMap(s)["Metadata"].Value().(map[string]dbus.Variant)
	id := meta["mpris:trackid"].Value().(dbus.ObjectPath)
	if !id.IsValid() || id == desktopNoTrack || strings.Contains(string(id), "private") || meta["xesam:title"].Value() != "Fictional video" || len(meta) != 3 {
		t.Fatal("invalid or overexposed metadata", meta)
	}
	m.apply(desktopCommand{kind: "position", id: desktopNoTrack, position: 1000000}, s)
	if p.position != 10*time.Second {
		t.Fatal("stale track ID changed current position")
	}
	m.apply(desktopCommand{kind: "position", id: id, position: 20000000}, s)
	if p.position != 20*time.Second {
		t.Fatal("exact position request failed")
	}
	m.apply(desktopCommand{kind: "seek", position: -1 << 62}, m.project())
	if p.position != 0 {
		t.Fatal("relative seek did not clamp safely")
	}
	m.apply(desktopCommand{kind: "seek", position: 1 << 62}, m.project())
	if p.position != p.Duration() {
		t.Fatal("relative seek overflow")
	}
	m.apply(desktopCommand{kind: "stop"}, m.project())
	if p.playing || p.position != 0 || m.project().status != "Stopped" {
		t.Fatal("Stop did not keep restartable decoder")
	}
	m.apply(desktopCommand{kind: "play"}, m.project())
	if !p.playing || m.project().status != "Playing" {
		t.Fatal("Play failed")
	}
	a.p = &desktopTestPlayer{}
	if m.project().id == id {
		t.Fatal("replacement player reused track ID")
	}
	for range cap(m.commands) {
		if e := m.enqueue(desktopCommand{kind: "pause"}); e != nil {
			t.Fatal(e)
		}
	}
	if e := m.enqueue(desktopCommand{kind: "pause"}); e == nil {
		t.Fatal("unbounded command queue")
	}
	m.cancel()
	if e := m.enqueue(desktopCommand{kind: "pause"}); e == nil {
		t.Fatal("closed bridge accepted commands")
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "tcp:host=example.invalid;unix:path=/tmp/disposable-test")
	if got := localDesktopSessionAddress(); got != "unix:path=/tmp/disposable-test" {
		t.Fatal("local session bus selection", got)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "tcp:host=example.invalid")
	if localDesktopSessionAddress() != "" {
		t.Fatal("network session address accepted")
	}
	if desktopMediaTitle("Line\nBreak") != "LineBreak" || len([]rune(desktopMediaTitle(strings.Repeat("界", 500)))) != 256 {
		t.Fatal("desktop title boundary")
	}
}

func TestDesktopMediaActualBus(t *testing.T) {
	if os.Getenv("TONTON_TEST_DBUS") != "1" {
		t.Skip("isolated D-Bus integration gate")
	}
	matrixEnabled(t, "MEDIA")
	d := t.TempDir()
	path := matrixFixture(t, d, matrixCases[0], "320x180", 20)
	next := filepath.Join(d, "following.mp4")
	if e := os.Link(path, next); e != nil {
		t.Fatal(e)
	}
	a, tt, _ := matrixOpen(t, d, path)
	original := a.p
	a.queue = []string{next}
	a.items[path] = film{Name: "Private synthetic video", Seconds: 20}
	a.items[next] = film{Name: "Second synthetic video", Seconds: 20}
	work := make(chan func(), 1)
	closed := make(chan struct{})
	m := newDesktopMedia(a, func(fn func()) {
		done := make(chan struct{})
		select {
		case work <- func() { fn(); close(done) }:
		case <-closed:
			return
		}
		select {
		case <-done:
		case <-closed:
		}
	})
	a.desktopMedia = m
	go m.run()
	t.Cleanup(func() {
		close(closed)
		m.cancel()
		select {
		case <-m.done:
		case <-time.After(2 * time.Second):
			t.Error("media service did not exit")
		}
		a.desktopMedia = nil
	})
	client, e := dbus.Connect(localDesktopSessionAddress())
	if e != nil {
		t.Fatal(e)
	}
	defer client.Close()
	obj := client.Object(desktopMediaName, desktopMediaObject)
	pump := func(label string, wait time.Duration, done func() bool) {
		t.Helper()
		deadline := time.Now().Add(wait)
		for time.Now().Before(deadline) {
			select {
			case fn := <-work:
				fn()
			default:
			}
			tt.Advance(10 * time.Millisecond)
			if done() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("waiting for %s: snapshot=%+v", label, m.snapshot.Load())
	}
	status := func() string {
		v, e := obj.GetProperty(desktopMediaPlayer + ".PlaybackStatus")
		if e != nil {
			return ""
		}
		s, _ := v.Value().(string)
		return s
	}
	call := func(method string, args ...any) {
		t.Helper()
		if e := obj.Call(desktopMediaPlayer+"."+method, 0, args...).Err; e != nil {
			t.Fatal(method, e)
		}
	}
	pump("registered active service", 5*time.Second, func() bool { return status() == "Playing" })
	v, e := obj.GetProperty(desktopMediaPlayer + ".Metadata")
	if e != nil {
		t.Fatal(e)
	}
	meta := v.Value().(map[string]dbus.Variant)
	id := meta["mpris:trackid"].Value().(dbus.ObjectPath)
	if meta["xesam:title"].Value() != "Private synthetic video" || len(meta) != 3 {
		t.Fatal("metadata did not limit private fields", meta)
	}
	if e := client.AddMatchSignal(dbus.WithMatchObjectPath(desktopMediaObject), dbus.WithMatchInterface(desktopMediaPlayer), dbus.WithMatchMember("Seeked")); e != nil {
		t.Fatal(e)
	}
	signals := make(chan *dbus.Signal, 8)
	client.Signal(signals)
	defer client.RemoveSignal(signals)
	call("Pause")
	pump("actual paused decoder and desktop status", 5*time.Second, func() bool { return a.p == original && !a.p.Playing() && status() == "Paused" })
	call("SetPosition", id, int64(5250000))
	pump("actual seeked blue frame", 5*time.Second, func() bool {
		return a.p == original && !a.p.Playing() && a.p.Position() > 5*time.Second && a.p.Position() < 5500*time.Millisecond && matrixMarker(tt) == 2
	})
	pump("actual Seeked signal", 5*time.Second, func() bool {
		select {
		case sig := <-signals:
			if len(sig.Body) == 1 {
				if pos, ok := sig.Body[0].(int64); ok {
					return pos >= 5000000 && pos <= 5500000
				}
			}
		default:
		}
		return false
	})
	call("SetPosition", desktopNoTrack, int64(1000000))
	// Force at least one post-command projection while paused.
	pump("desktop position remains current", 2*time.Second, func() bool { return m.snapshot.Load().position >= 5000000 && len(m.commands) == 0 })
	if a.p.Position() < 5*time.Second {
		t.Fatal("stale SetPosition changed actual decoder")
	}
	if e := obj.SetProperty(desktopMediaPlayer+".Volume", dbus.MakeVariant(.42)); e != nil {
		t.Fatal(e)
	}
	if e := obj.SetProperty(desktopMediaPlayer+".Rate", dbus.MakeVariant(1.5)); e != nil {
		t.Fatal(e)
	}
	pump("desktop volume and rate applied", 3*time.Second, func() bool { return a.Volume == .42 && a.Rate == 1.5 })
	if a.p.Position() < 5*time.Second || a.p.Position() > 5500*time.Millisecond {
		t.Fatal("stale desktop track ID changed actual paused position")
	}
	call("Seek", int64(-2000000))
	pump("actual relative seek through MPRIS", 5*time.Second, func() bool {
		return a.p.Position() > 3*time.Second && a.p.Position() < 3500*time.Millisecond && matrixMarker(tt) == 1
	})
	if e := obj.SetProperty(desktopMediaPlayer+".Rate", dbus.MakeVariant(99.0)); e == nil {
		t.Fatal("invalid desktop rate accepted")
	}
	call("Next")
	pump("next video loaded and remained paused", 8*time.Second, func() bool {
		return a.now == next && a.loaded && a.p != original && !a.p.Playing() && m.snapshot.Load().id != id && status() == "Paused"
	})
	call("Previous")
	pump("previous video loaded and remained paused", 8*time.Second, func() bool {
		return a.now == path && a.loaded && !a.p.Playing() && m.snapshot.Load().id != id && status() == "Paused"
	})
	call("Next")
	pump("next video again from ordered reverse navigation", 8*time.Second, func() bool {
		return a.now == next && a.loaded && !a.p.Playing() && status() == "Paused"
	})
	call("Stop")
	pump("stop then actual zero marker", 5*time.Second, func() bool {
		return status() == "Stopped" && a.p.Position() < 250*time.Millisecond && matrixMarker(tt) == 0
	})
	call("Play")
	pump("actual resumed playback from start", 5*time.Second, func() bool { return status() == "Playing" && a.p.Playing() && a.p.Position() > 300*time.Millisecond })
	if e := obj.Call(desktopMediaPlayer+".OpenUri", 0, "file://"+path).Err; e == nil {
		t.Fatal("desktop service accepted arbitrary open URI")
	}
	t.Log("private D-Bus: actual metadata, paused seek pixels and Seeked signal, desktop volume/rate, next video, stop and restart passed")
}
