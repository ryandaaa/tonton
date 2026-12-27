package main

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

const hudDuration = 1500 * time.Millisecond
const hudFade = 180 * time.Millisecond

type playerHUD struct {
	text       string
	shown      time.Time
	seekTarget float64
	seekAt     time.Time
}

func (a *app) volumeHUD(now time.Time) {
	a.hud.text = fmt.Sprintf("Volume: %d%%", int(math.Round(max(0, min(1, a.Volume))*100)))
	a.hud.shown = now
}

func (a *app) seekBase(position float64, now time.Time) float64 {
	// GStreamer seeks asynchronously. Repeated presses should accumulate from
	// the requested destination while the decoder catches up.
	if !a.hud.seekAt.IsZero() && now.Sub(a.hud.seekAt) < 600*time.Millisecond {
		return a.hud.seekTarget
	}
	return position
}

func (a *app) seekHUD(target float64, delta *float64, now time.Time) {
	a.hud.seekTarget, a.hud.seekAt = target, now
	a.hud.text = clock(target)
	if delta != nil {
		seconds := int(math.Round(*delta))
		if seconds != 0 {
			a.hud.text += fmt.Sprintf(" [%+ds]", seconds)
		}
	}
	a.hud.shown = now
}

func (h playerHUD) opacity(now time.Time, reduceMotion bool) float32 {
	if h.text == "" || h.shown.IsZero() {
		return 0
	}
	age := now.Sub(h.shown)
	if age < 0 || age >= hudDuration {
		return 0
	}
	if reduceMotion {
		return 1
	}
	if age > hudDuration-hudFade {
		return float32(hudDuration-age) / float32(hudFade)
	}
	return 1
}

func (s screen) drawHUD(w, height float32) {
	h := s.hud
	alpha := h.opacity(time.Now(), s.ReducedMotion || s.c.Preferences().ReduceMotion)
	if alpha <= 0 {
		return
	}
	ui.Row(s.c).Absolute().Left(0).Top(max(100, height*.19)).Width(w).Center().Opacity(alpha).Children(func() {
		ui.Row(s.c.Key("player feedback")).Background(ui.RGBA(24, 28, 36, .97)).Radius(12).Padding(10, 18).Center().Children(func() {
			s.txt(h.text, 17).Label(h.text)
		})
	})
}

// Live streams may not report a duration. Keep their seek target non-negative.
func seekTarget(seconds, duration float64) float64 {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return 0
	}
	seconds = max(0, seconds)
	if duration > 0 && !math.IsNaN(duration) && !math.IsInf(duration, 0) {
		return min(seconds, duration)
	}
	return seconds
}
