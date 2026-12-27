//go:build linux

package main

import (
	"context"
	"fmt"
	"math"
	"os"
	"reflect"
	"sort"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/egoist/mygo"
	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
)

const (
	desktopMediaRoot                   = "org.mpris.MediaPlayer2"
	desktopMediaPlayer                 = desktopMediaRoot + ".Player"
	desktopMediaName                   = desktopMediaRoot + ".tonton"
	desktopProperties                  = "org.freedesktop.DBus.Properties"
	desktopMediaObject dbus.ObjectPath = "/org/mpris/MediaPlayer2"
	desktopNoTrack     dbus.ObjectPath = "/org/mpris/MediaPlayer2/TrackList/NoTrack"
)

type desktopMediaSnapshot struct {
	id                               dbus.ObjectPath
	title, status                    string
	position, duration               int64 // microseconds
	rate, volume                     float64
	next, seek, canRaise, fullscreen bool
}
type desktopCommand struct {
	kind     string
	id       dbus.ObjectPath
	position int64
	number   float64
	flag     bool
}

// All app/player operations are dispatched to the native UI owner. D-Bus
// method goroutines read only immutable snapshots and submit bounded
// commands. No filename, filesystem path, URL or artwork is exported.
type desktopMedia struct {
	a        *app
	address  string
	dispatch func(func())
	ctx      context.Context
	cancel   context.CancelFunc
	done     chan struct{}
	wake     chan struct{}
	commands chan desktopCommand
	snapshot atomic.Pointer[desktopMediaSnapshot]
	// UI thread only
	lastPlayer, stoppedPlayer playbackPlayer
	generation                uint64
	trackID                   dbus.ObjectPath
}

func newDesktopMedia(a *app, dispatch func(func())) *desktopMedia {
	ctx, cancel := context.WithCancel(context.Background())
	m := &desktopMedia{a: a, address: localDesktopSessionAddress(), dispatch: dispatch, ctx: ctx, cancel: cancel, done: make(chan struct{}), wake: make(chan struct{}, 1), commands: make(chan desktopCommand, 32), trackID: desktopNoTrack}
	m.snapshot.Store(m.project())
	return m
}
func localDesktopSessionAddress() string {
	// Never autolaunch or use a network fallback: only the local UNIX
	// session bus provided by the desktop environment is relevant.
	for _, address := range strings.Split(os.Getenv("DBUS_SESSION_BUS_ADDRESS"), ";") {
		if strings.HasPrefix(address, "unix:") {
			return address
		}
	}
	return ""
}
func (a *app) startDesktopMedia() {
	// No automatic D-Bus launch in a headless or unusual session.
	if localDesktopSessionAddress() == "" {
		return
	}
	a.desktopMedia = newDesktopMedia(a, mygo.RunOnMain)
	go a.desktopMedia.run()
}
func (a *app) desktopMediaChanged() {
	if m := a.desktopMedia; m != nil {
		m.notify()
	}
}
func (a *app) closeDesktopMedia() {
	if m := a.desktopMedia; m != nil {
		m.cancel()
		select {
		case <-m.done:
		case <-time.After(time.Second):
		}
		a.desktopMedia = nil
	}
}
func (m *desktopMedia) notify() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}
func (m *desktopMedia) enqueue(c desktopCommand) *dbus.Error {
	if m.ctx.Err() != nil {
		return dbus.MakeFailedError(fmt.Errorf("Tonton media controls closed"))
	}
	select {
	case m.commands <- c:
		return nil
	default:
		return dbus.MakeFailedError(fmt.Errorf("Tonton is handling media controls; retry"))
	}
}
func desktopMediaTitle(raw string) string {
	name := strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(raw, "�")))
	runes := []rune(name)
	if len(runes) > 256 {
		name = string(runes[:256])
	}
	if name == "" {
		return "Video"
	}
	return name
}
func (m *desktopMedia) project() *desktopMediaSnapshot {
	a, p := m.a, m.a.p
	s := &desktopMediaSnapshot{id: desktopNoTrack, status: "Stopped", rate: a.Rate, volume: a.Volume, canRaise: a.win != nil, fullscreen: a.full}
	if p != m.lastPlayer {
		m.lastPlayer = p
		m.stoppedPlayer = nil
		m.generation++
		m.trackID = desktopNoTrack
		if p != nil {
			m.trackID = dbus.ObjectPath(fmt.Sprintf("/org/mpris/MediaPlayer2/track/t%d_%d", os.Getpid(), m.generation))
		}
	}
	if p == nil {
		return s
	}
	s.id = m.trackID
	s.title = desktopMediaTitle(a.items[a.now].Name)
	s.duration = max(int64(0), p.Duration().Microseconds())
	s.position = max(int64(0), p.Position().Microseconds())
	if s.duration > 0 {
		s.position = min(s.duration, s.position)
	}
	s.status = "Paused"
	if p.Playing() {
		s.status = "Playing"
		m.stoppedPlayer = nil
	} else if m.stoppedPlayer == p {
		s.status = "Stopped"
	}
	s.seek = p.Ready() && s.duration > 0
	s.next = len(a.queue) > 0 && !a.libraryPathUnavailable(a.queue[0])
	return s
}
func (m *desktopMedia) onUI(c *desktopCommand) *desktopMediaSnapshot {
	m.dispatch(func() {
		if m.ctx.Err() != nil {
			return
		}
		before := m.project()
		if c != nil {
			m.apply(*c, before)
		}
		m.snapshot.Store(m.project())
		if c != nil && m.a.win != nil {
			m.a.win.Invalidate()
		}
	})
	return m.snapshot.Load()
}
func (m *desktopMedia) apply(c desktopCommand, s *desktopMediaSnapshot) {
	a, p := m.a, m.a.p
	if c.kind == "raise" {
		if a.win != nil {
			a.win.Show()
			a.win.Focus()
		}
		return
	}
	if c.kind == "fullscreen" {
		a.setFullscreen(c.flag)
		return
	}
	if p == nil {
		if c.kind == "volume" {
			a.Volume = c.number
			a.save()
		}
		if c.kind == "rate" && c.number >= .25 && c.number <= 4 {
			a.Rate = c.number
			a.save()
		}
		return
	}
	switch c.kind {
	case "play":
		m.stoppedPlayer = nil
		p.Play()
	case "pause":
		if p.Playing() {
			p.Pause()
		}
	case "toggle":
		if p.Playing() {
			p.Pause()
		} else {
			m.stoppedPlayer = nil
			p.Play()
		}
	case "stop":
		p.Pause()
		if s.seek {
			p.Seek(0)
		}
		m.stoppedPlayer = p
	case "next":
		// Preserve Pause during a desktop-initiated next-video request.
		if !s.next {
			return
		}
		k := a.queue[0]
		if a.openVideoChecked(k, k, nil, nil, !p.Playing()) {
			a.queue = a.queue[1:]
		}
	case "seek", "position":
		if !s.seek {
			return
		}
		var target int64
		if c.kind == "position" {
			if c.id != s.id || c.position < 0 || c.position > s.duration {
				return
			}
			target = c.position
		} else {
			if c.position < -s.position {
				target = 0
			} else if c.position > s.duration-s.position {
				if s.next {
					m.apply(desktopCommand{kind: "next"}, s)
					return
				}
				target = s.duration
			} else {
				target = s.position + c.position
			}
		}
		// A decoder's duration is represented by time.Duration, so a
		// validated target in microseconds cannot overflow conversion.
		p.Seek(time.Duration(target) * time.Microsecond)
		m.stoppedPlayer = nil
		a.seekHUD(time.Duration(target).Seconds(), nil, time.Now())
		a.motion = time.Now()
	case "rate":
		if c.number == 0 {
			p.Pause()
		} else {
			a.setPlaybackRate(c.number)
		}
	case "volume":
		a.setPlayerVolume(c.number)
	}
}

type desktopPlayerMethods struct{ m *desktopMedia }

func (r desktopPlayerMethods) Next() *dbus.Error     { return r.m.enqueue(desktopCommand{kind: "next"}) }
func (r desktopPlayerMethods) Previous() *dbus.Error { return nil } // No reverse queue is advertised.
func (r desktopPlayerMethods) Pause() *dbus.Error    { return r.m.enqueue(desktopCommand{kind: "pause"}) }
func (r desktopPlayerMethods) PlayPause() *dbus.Error {
	return r.m.enqueue(desktopCommand{kind: "toggle"})
}
func (r desktopPlayerMethods) Stop() *dbus.Error { return r.m.enqueue(desktopCommand{kind: "stop"}) }
func (r desktopPlayerMethods) Play() *dbus.Error { return r.m.enqueue(desktopCommand{kind: "play"}) }
func (r desktopPlayerMethods) SeekOffset(offset int64) *dbus.Error {
	return r.m.enqueue(desktopCommand{kind: "seek", position: offset})
}
func (r desktopPlayerMethods) SetPosition(id dbus.ObjectPath, pos int64) *dbus.Error {
	return r.m.enqueue(desktopCommand{kind: "position", id: id, position: pos})
}
func (r desktopPlayerMethods) OpenUri(string) *dbus.Error {
	return dbus.NewError("org.freedesktop.DBus.Error.NotSupported", []any{"Open videos in Tonton directly"})
}

type desktopRootMethods struct{ m *desktopMedia }

func (r desktopRootMethods) Raise() *dbus.Error { return r.m.enqueue(desktopCommand{kind: "raise"}) }
func (r desktopRootMethods) Quit() *dbus.Error {
	return dbus.NewError("org.freedesktop.DBus.Error.NotSupported", []any{"Close Tonton normally"})
}

func desktopRootMap(s *desktopMediaSnapshot) map[string]dbus.Variant {
	return desktopVariants(map[string]any{"Identity": "Tonton", "DesktopEntry": "tonton", "CanQuit": false, "CanRaise": s.canRaise, "Fullscreen": s.fullscreen, "CanSetFullscreen": s.canRaise, "HasTrackList": false, "SupportedUriSchemes": []string{}, "SupportedMimeTypes": []string{}})
}
func desktopPlayerMap(s *desktopMediaSnapshot) map[string]dbus.Variant {
	metadata := map[string]dbus.Variant{}
	if s.id != desktopNoTrack {
		metadata = desktopVariants(map[string]any{"mpris:trackid": s.id, "xesam:title": s.title, "mpris:length": s.duration})
	}
	active := s.id != desktopNoTrack
	return desktopVariants(map[string]any{"PlaybackStatus": s.status, "LoopStatus": "None", "Shuffle": false, "Rate": s.rate, "Volume": s.volume, "Position": s.position, "MinimumRate": .25, "MaximumRate": 4.0, "Metadata": metadata, "CanControl": true, "CanGoNext": s.next, "CanGoPrevious": false, "CanPlay": active, "CanPause": active, "CanSeek": s.seek})
}
func desktopVariants(values map[string]any) map[string]dbus.Variant {
	rows := make(map[string]dbus.Variant, len(values))
	for k, v := range values {
		rows[k] = dbus.MakeVariant(v)
	}
	return rows
}

type desktopPropertyMethods struct{ m *desktopMedia }

func (r desktopPropertyMethods) GetAll(iface string) (map[string]dbus.Variant, *dbus.Error) {
	s := r.m.snapshot.Load()
	switch iface {
	case desktopMediaRoot:
		return desktopRootMap(s), nil
	case desktopMediaPlayer:
		return desktopPlayerMap(s), nil
	default:
		return nil, dbus.NewError("org.freedesktop.DBus.Error.UnknownInterface", nil)
	}
}
func (r desktopPropertyMethods) Get(iface, key string) (dbus.Variant, *dbus.Error) {
	fields, err := r.GetAll(iface)
	if err != nil {
		return dbus.Variant{}, err
	}
	v, ok := fields[key]
	if !ok {
		return dbus.Variant{}, dbus.NewError("org.freedesktop.DBus.Error.UnknownProperty", nil)
	}
	return v, nil
}
func (r desktopPropertyMethods) Set(iface, key string, v dbus.Variant) *dbus.Error {
	if _, err := r.Get(iface, key); err != nil {
		return err
	}
	bad := func() *dbus.Error { return dbus.NewError("org.freedesktop.DBus.Error.InvalidArgs", nil) }
	switch {
	case iface == desktopMediaRoot && key == "Fullscreen":
		b, ok := v.Value().(bool)
		if !ok {
			return bad()
		}
		return r.m.enqueue(desktopCommand{kind: "fullscreen", flag: b})
	case iface == desktopMediaPlayer && (key == "Rate" || key == "Volume"):
		n, ok := v.Value().(float64)
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) {
			return bad()
		}
		if key == "Rate" {
			if n != 0 && (n < .25 || n > 4) {
				return bad()
			}
			return r.m.enqueue(desktopCommand{kind: "rate", number: n})
		}
		return r.m.enqueue(desktopCommand{kind: "volume", number: min(1, max(0, n))})
	case iface == desktopMediaPlayer && key == "LoopStatus":
		if s, ok := v.Value().(string); ok && s == "None" {
			return nil
		}
		return bad()
	case iface == desktopMediaPlayer && key == "Shuffle":
		if b, ok := v.Value().(bool); ok && !b {
			return nil
		}
		return bad()
	}
	return dbus.NewError("org.freedesktop.DBus.Error.PropertyReadOnly", nil)
}
func desktopIntrospection(fields map[string]dbus.Variant, writable map[string]bool) []introspect.Property {
	result := make([]introspect.Property, 0, len(fields))
	for k, v := range fields {
		access := "read"
		if writable[k] {
			access = "readwrite"
		}
		p := introspect.Property{Name: k, Type: v.Signature().String(), Access: access}
		if k == "Position" {
			p.Annotations = []introspect.Annotation{{Name: "org.freedesktop.DBus.Property.EmitsChangedSignal", Value: "false"}}
		}
		result = append(result, p)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result
}

func (m *desktopMedia) run() {
	defer close(m.done)
	if m.address == "" {
		return
	}
	conn, e := dbus.Connect(m.address, dbus.WithContext(m.ctx))
	if e != nil {
		return
	}
	defer conn.Close()
	root, player, props := desktopRootMethods{m}, desktopPlayerMethods{m}, desktopPropertyMethods{m}
	if conn.Export(root, desktopMediaObject, desktopMediaRoot) != nil || conn.ExportWithMap(player, map[string]string{"SeekOffset": "Seek"}, desktopMediaObject, desktopMediaPlayer) != nil || conn.Export(props, desktopMediaObject, desktopProperties) != nil {
		return
	}
	s := m.snapshot.Load()
	playerMethods := introspect.Methods(player)
	for i := range playerMethods {
		if playerMethods[i].Name == "SeekOffset" {
			playerMethods[i].Name = "Seek"
		}
	}
	node := &introspect.Node{Interfaces: []introspect.Interface{
		{Name: desktopMediaRoot, Methods: introspect.Methods(root), Properties: desktopIntrospection(desktopRootMap(s), map[string]bool{"Fullscreen": true})},
		{Name: desktopMediaPlayer, Methods: playerMethods, Properties: desktopIntrospection(desktopPlayerMap(s), map[string]bool{"Rate": true, "Volume": true, "LoopStatus": true, "Shuffle": true}), Signals: []introspect.Signal{{Name: "Seeked", Args: []introspect.Arg{{Name: "Position", Type: "x"}}}}},
		{Name: desktopProperties, Methods: introspect.Methods(props), Signals: []introspect.Signal{{Name: "PropertiesChanged", Args: []introspect.Arg{{Type: "s"}, {Type: "a{sv}"}, {Type: "as"}}}}},
	}}
	if conn.Export(introspect.NewIntrospectable(node), desktopMediaObject, "org.freedesktop.DBus.Introspectable") != nil {
		return
	}
	reply, e := conn.RequestName(desktopMediaName, dbus.NameFlagDoNotQueue)
	if e != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		return
	}
	// Start with the latest UI state after service registration. Only one
	// dispatcher is outstanding; a minimized window does not need to draw
	// for a desktop media command or position publication to work.
	last := s
	lastAt := time.Now()
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	for {
		var cmd *desktopCommand
		select {
		case <-m.ctx.Done():
			return
		case <-conn.Context().Done():
			return
		case c := <-m.commands:
			cmd = &c
		case <-m.wake:
		case <-ticker.C:
			if last.id == desktopNoTrack {
				continue
			}
		}
		next := m.onUI(cmd)
		now := time.Now()
		for _, row := range []struct {
			iface    string
			old, new map[string]dbus.Variant
		}{
			{desktopMediaRoot, desktopRootMap(last), desktopRootMap(next)},
			{desktopMediaPlayer, desktopPlayerMap(last), desktopPlayerMap(next)},
		} {
			changed := map[string]dbus.Variant{}
			for k, v := range row.new {
				if k != "Position" && !reflect.DeepEqual(v, row.old[k]) {
					changed[k] = v
				}
			}
			if len(changed) > 0 {
				_ = conn.Emit(desktopMediaObject, desktopProperties+".PropertiesChanged", row.iface, changed, []string{})
			}
		}
		// Signal a discontinuity observed in the actual decoder clock,
		// not merely the desired position from an asynchronous command.
		if last.id == next.id && next.id != desktopNoTrack {
			base := last.position
			if last.status == "Playing" {
				base += int64(float64(now.Sub(lastAt).Microseconds()) * last.rate)
			}
			if math.Abs(float64(next.position-base)) > 750000 && math.Abs(float64(next.position-last.position)) > 750000 {
				_ = conn.Emit(desktopMediaObject, desktopMediaPlayer+".Seeked", next.position)
			}
		}
		last, lastAt = next, now
	}
}
