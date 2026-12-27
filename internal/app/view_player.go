package app

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"math"
	"strings"
	"time"
)

func (s screen) exit() {
	s.clearQueue()
	s.stop()
	if s.full && s.win != nil {
		s.win.SetFullScreen(false)
		s.full = false
	}
}
func (s screen) player() {
	a, c, p := s.app, s.c, s.p
	a.pollBackendNotice()
	a.advancedShortcuts(c)
	if e := p.Err(); e != nil {
		a.failed(a.now, e)
		s.exit()
		c.Invalidate()
		return
	}
	if p.Ready() && !a.loaded {
		a.loaded = true
		a.motion = c.Now()
		if advanced := a.advanced(); advanced != nil {
			advanced.SubtitleAppearance(a.SubStyle)
			if a.pendingSidecar != "" {
				path := a.pendingSidecar
				a.pendingSidecar = ""
				a.loadSidecar(path)
			}
		}
		p.SetRate(a.Rate)
		if a.pausedOnLoad {
			p.Pause()
			a.pausedOnLoad = false
		}
		if a.now != "" && !a.Watched[a.now] && a.Pos[a.now] > 0 {
			p.Seek(time.Duration(a.Pos[a.now] * 1e9))
		}
	}
	if p.Ended() && a.loaded {
		if !a.advanceQueue() {
			// A missing next source must not silently consume more entries.
			s.exit()
		}
		c.Invalidate()
		return
	}
	s.ink = ui.Hex("#ffffff")
	s.soft = ui.RGBA(29, 32, 41, .85)
	togglePlay := func() {
		if p.Playing() {
			p.Pause()
		} else {
			p.Play()
		}
		a.motion = c.Now()
	}
	if !a.opened && c.Shortcut(0, ui.KeyEnter) {
		a.setFullscreen(!a.full)
	}
	if !a.opened && c.Shortcut(0, ui.KeySpace) {
		togglePlay()
	}
	if !a.opened && c.Shortcut(0, ui.KeyN) && a.navigateQueue(true, true) {
		c.Invalidate()
		return
	}
	if !a.opened && c.Shortcut(0, ui.KeyP) && a.navigateQueue(false, true) {
		c.Invalidate()
		return
	}
	if !a.opened {
		if c.Shortcut(0, ui.KeyBracketLeft) {
			a.adjustSubtitleDelay(-500 * time.Millisecond)
		}
		if c.Shortcut(0, ui.KeyBracketRight) {
			a.adjustSubtitleDelay(500 * time.Millisecond)
		}
		if c.Shortcut(ui.Alt, ui.KeyBracketLeft) {
			a.adjustAudioDelay(-100 * time.Millisecond)
		}
		if c.Shortcut(ui.Alt, ui.KeyBracketRight) {
			a.adjustAudioDelay(100 * time.Millisecond)
		}
	}
	if !a.opened && c.Shortcut(0, ui.KeyUp) {
		a.setPlayerVolume(a.Volume + .05)
	}
	if !a.opened && c.Shortcut(0, ui.KeyDown) {
		a.setPlayerVolume(a.Volume - .05)
	}
	if !a.opened && c.Shortcut(0, ui.KeyM) {
		a.toggleMute()
	}
	if _, ok := p.(displayedFrameCapturer); ok && !a.opened && c.Shortcut(ui.Shift, ui.KeyS) {
		a.saveDisplayedFrame()
	}
	secs, d := p.Position().Seconds(), p.Duration().Seconds()
	jump := func(sec float64, relative bool) {
		now := time.Now()
		base := a.seekBase(secs, now)
		target := seekTarget(sec, d)
		var delta *float64
		if relative {
			change := target - base
			delta = &change
		}
		p.Seek(time.Duration(target * 1e9))
		a.seekHUD(target, delta, now)
		a.motion = c.Now()
	}
	step := func(seconds float64) {
		jump(a.seekBase(secs, time.Now())+seconds, true)
	}
	if !a.opened && c.Shortcut(0, ui.KeyLeft) {
		step(-10)
	}
	if !a.opened && c.Shortcut(0, ui.KeyRight) {
		step(10)
	}
	if time.Since(a.last) > 5*time.Second && a.loaded && a.now != "" {
		a.recordPlaybackProgress(a.now, secs, false)
		a.last = time.Now()
		a.save()
	}
	root := ui.Column(c).Fill().Background(ui.Hex("#000000"))
	x, y, over := root.PointerPosition()
	if over && (x != a.mx || y != a.my) {
		a.mx = x
		a.my = y
		a.motion = c.Now()
	}
	_, h := c.Size()
	buffering, bufferPercent := false, -1
	if stream, ok := p.(bufferingPlayer); ok {
		buffering, bufferPercent = stream.Buffering()
	}
	visible := !p.Playing() || buffering || a.opened || c.Now().Sub(a.motion) < 3*time.Second || over && (y < 96 || y > h-115)
	alpha := s.motionValue(root, "chrome", visible, 160)
	root.Children(func() {
		video := p.Surface(c, s.w, h).OnClick(togglePlay)
		if video.RightClicked() {
			a.popup("Audio & subtitles", "", x, y)
		}
		if a.full && !visible && !a.opened && alpha <= 0 {
			video.Cursor(ui.CursorNone)
		}
		if buffering || !a.loaded && time.Since(a.last) > 350*time.Millisecond {
			text := "Opening video…"
			if buffering {
				text = "Buffering…"
				if bufferPercent >= 0 {
					text = fmt.Sprintf("Buffering %d%%", bufferPercent)
				}
			}
			ui.Row(c).Absolute().Top(0).Left(0).Size(s.w, h).Center().Children(func() {
				ui.Row(c).Radius(10).Background(ui.RGBA(0, 0, 0, .72)).Padding(10, 18).Children(func() { s.txt(text, 16).TextColor(ui.Hex("#ffffff")) })
			})
		}
		if a.advanced() == nil {
			if sub := a.activeSubtitle(p.Position() - a.subtitleDelay); sub != "" {
				style := a.SubStyle
				bottom := max(float32(20), h*float32(100-style.Position)/100)
				if alpha > 0 {
					bottom = max(bottom, 112)
				}
				bg := ui.RGBA(0, 0, 0, .78)
				if style.Background == "#00000000" {
					bg = ui.Transparent
				} else if style.Background == "#80000000" {
					bg = ui.RGBA(0, 0, 0, .5)
				}
				ui.Row(c).Absolute().Left(0).Bottom(bottom).Width(s.w).Center().Children(func() {
					ui.Column(c).MaxWidth(s.w-40).Background(bg).Radius(5).Padding(5, 12).AlignItems(ui.Center).Gap(2).Children(func() {
						for _, line := range strings.Split(sub, "\n") {
							ui.Text(c, line).Font("Bold").FontSize(float32(style.Size) * .55).TextColor(ui.Hex(style.Color)).TextAlign(ui.Center)
						}
					})
				})
			}
		}
		if alpha > 0 {
			ui.Row(c).Absolute().Top(0).Left(0).Width(s.w).Height(96).Gradient(ui.RGBA(0, 0, 0, .85), ui.Transparent, 180).AlignItems(ui.Center).Padding(0, 30).Gap(16).Opacity(alpha).Children(func() { s.icon("Back", s.exit); s.txt(a.items[a.now].Name, 20).Grow(1) })
			ui.Column(c).Grow(1)
			ui.Column(c).Absolute().Left(0).Bottom(0).Width(s.w).Gradient(ui.Transparent, ui.RGBA(0, 0, 0, .9), 180).Padding(42, 35, 24, 35).Opacity(alpha).Gap(10).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(14).Children(func() {
					s.txt(clock(secs), 14)
					a.seek = secs
					if ui.Slider(c, &a.seek, 0, math.Max(d, 1)).Grow(1).Label("Seek").Changed() {
						jump(a.seek, false)
					}
					s.txt(clock(d), 14)
				})
				ui.Row(c).Gap(14).AlignItems(ui.Center).Children(func() {
					s.btn("−10", func() { step(-10) })
					n := "Play"
					if p.Playing() {
						n = "Pause"
					}
					s.icon(n, togglePlay)
					s.btn("+10", func() { step(10) })
					s.txt("Volume", 13)
					beforeVolume := a.Volume
					if ui.Slider(c, &a.Volume, 0, 1).Width(115).Changed() {
						if beforeVolume > 0 {
							a.lastAudibleVolume = beforeVolume
						}
						a.setPlayerVolume(a.Volume)
					}
					ui.Column(c).Grow(1)
					s.btn(fmt.Sprint(a.Rate, "×"), func() { a.popup("Playback tools", "", s.w-435, h-302) })
					s.btn("Audio & subtitles", func() { a.popup("Audio & subtitles", "", s.w-290, h-390) })
					s.icon("Expand", func() { a.setFullscreen(!a.full) })
				})
			})
		}
		s.drawHUD(s.w, h)
		s.drawPlayerNotice()
		if a.opened {
			s.paper = ui.Hex("#202735")
			s.soft = ui.Hex("#303847")
			s.ink = ui.Hex("#f1f4fa")
			s.mut = ui.Hex("#a6afbd")
			s.overlay(1, s.w, h)
		}
	})
	c.After(time.Millisecond * 100)
}
