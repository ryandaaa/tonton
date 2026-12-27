package main

import (
	"fmt"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
)

// Optional native transport tools. They are not advertised by a backend
// that cannot implement them accurately (e.g. frame stepping).
type playbackChapter struct {
	ID    int
	Title string
	At    time.Duration
}
type playbackLoop struct {
	Start, End       time.Duration
	HasStart, HasEnd bool
}
type advancedTransport interface {
	Chapters() []playbackChapter
	SelectChapter(int) bool
	LoopRange() playbackLoop
	MarkLoopStart(time.Duration) bool
	MarkLoopEnd(time.Duration) bool
	ClearLoopRange() bool
	StepFrame(bool) bool
}

func (a *app) transport() advancedTransport {
	p, _ := a.p.(advancedTransport)
	return p
}
func (a *app) setPlaybackRate(r float64) {
	if a.p == nil || r < .25 || r > 4 {
		return
	}
	a.Rate = r
	a.p.SetRate(r)
	a.hud.text = fmt.Sprintf("Playback speed %g×", r)
	a.hud.shown = time.Now()
	a.save()
}
func (a *app) chapterJump(next bool) {
	p := a.transport()
	if p == nil || a.p == nil {
		return
	}
	chapters := p.Chapters()
	now := a.p.Position()
	id := -1
	if next {
		for _, ch := range chapters {
			if ch.At > now+250*time.Millisecond {
				id = ch.ID
				break
			}
		}
	} else {
		// Previous restarts current chapter when more than 3s into it.
		for _, ch := range chapters {
			if ch.At <= now-3*time.Second {
				id = ch.ID
			}
		}
		if id < 0 && len(chapters) > 0 {
			id = chapters[0].ID
		}
	}
	if id >= 0 && !p.SelectChapter(id) {
		a.notice = "Chapter unavailable."
	}
}
func (a *app) frameStep(back bool) {
	p := a.transport()
	if p == nil {
		return
	}
	if !p.StepFrame(back) {
		a.notice = "Frame step unavailable."
		return
	}
	a.motion = time.Now()
}
func (a *app) setLoopStart() {
	if p := a.transport(); p != nil && a.p != nil {
		if !p.MarkLoopStart(a.p.Position()) {
			a.notice = "Could not set loop start."
		}
	}
}
func (a *app) setLoopEnd() {
	if p := a.transport(); p != nil && a.p != nil {
		loop := p.LoopRange()
		if !loop.HasStart || a.p.Position() < loop.Start+500*time.Millisecond {
			a.notice = "Choose an end at least 0.5s after the start."
			return
		}
		if !p.MarkLoopEnd(a.p.Position()) {
			a.notice = "Could not set loop end."
		}
	}
}
func (s screen) transportMenu() {
	a := s.app
	s.menuRow("Speed "+fmt.Sprint(a.Rate, "×"), func() { a.popup("Playback speed", "", a.x, a.y) })
	if _, ok := a.p.(videoViewControls); ok {
		s.menuRow("Video view", func() { a.popup("Video view", "", a.x, a.y) })
	}
	if _, ok := a.p.(displayedFrameCapturer); ok {
		s.menuRow("Save frame", func() { a.opened = false; a.saveDisplayedFrame() })
	}
	if len(a.queueBack) > 0 {
		s.menuRow("Previous video", func() { a.opened = false; a.navigateQueue(false, true) })
	}
	if len(a.queue) > 0 {
		s.menuRow("Next video", func() { a.opened = false; a.navigateQueue(true, true) })
	}
	if p := a.transport(); p != nil {
		if len(p.Chapters()) > 0 {
			s.menuRow("Chapters", func() { a.popup("Chapters", "", a.x, a.y) })
		}
		s.menuRow("Loop range", func() { a.popup("Loop range", "", a.x, a.y) })
		s.menuRow("Next frame   .", func() { a.opened = false; a.frameStep(false) })
		s.menuRow("Previous frame   ,", func() { a.opened = false; a.frameStep(true) })
	}
}
func (s screen) chapterMenu() {
	a := s.app
	p := a.transport()
	if p == nil || a.p == nil {
		return
	}
	s.menuRow("Back", func() { a.popup("Playback tools", "", a.x, a.y) })
	ch := p.Chapters()
	current := -1
	for _, c := range ch {
		if c.At <= a.p.Position()+100*time.Millisecond {
			current = c.ID
		}
	}
	for _, c := range ch {
		title := c.Title
		if title == "" {
			title = "Chapter " + strconv.Itoa(c.ID+1)
		}
		s.trackRow("chapter"+strconv.Itoa(c.ID), clock(c.At.Seconds())+"  "+title, current == c.ID, func() {
			if !p.SelectChapter(c.ID) {
				a.notice = "Chapter unavailable."
			}
			a.opened = false
		})
	}
}
func (s screen) loopMenu() {
	a := s.app
	p := a.transport()
	if p == nil || a.p == nil {
		return
	}
	s.menuRow("Back", func() { a.popup("Playback tools", "", a.x, a.y) })
	l := p.LoopRange()
	label := "Set start"
	if l.HasStart {
		label = "Start  " + clock(l.Start.Seconds())
	}
	s.menuRow(label, func() { a.setLoopStart() })
	label = "Set end"
	if l.HasEnd {
		label = "End  " + clock(l.End.Seconds())
	}
	if l.HasStart {
		s.menuRow(label, func() { a.setLoopEnd() })
	}
	if l.HasStart || l.HasEnd {
		s.menuRow("Clear loop", func() {
			if !p.ClearLoopRange() {
				a.notice = "Could not clear loop."
			}
		})
	}
}
func (s screen) speedMenu() {
	a := s.app
	s.menuRow("Back", func() { a.popup("Playback tools", "", a.x, a.y) })
	rates := []float64{.5, .75, 1, 1.25, 1.5, 2}
	if a.transport() != nil {
		rates = []float64{.25, .5, .75, 1, 1.25, 1.5, 2, 3, 4}
	}
	for _, r := range rates {
		s.trackRow("speed"+fmt.Sprint(r), fmt.Sprint(r, "×"), a.Rate == r, func() { a.setPlaybackRate(r); a.opened = false })
	}
}
func (a *app) advancedShortcuts(c *ui.Context) {
	if a.opened || a.transport() == nil {
		return
	}
	if c.Shortcut(0, ui.KeyPeriod) {
		a.frameStep(false)
	}
	if c.Shortcut(0, ui.KeyComma) {
		a.frameStep(true)
	}
	if c.Shortcut(0, ui.KeyPageUp) {
		a.chapterJump(false)
	}
	if c.Shortcut(0, ui.KeyPageDown) {
		a.chapterJump(true)
	}
}

func (a *app) setPlayerVolume(volume float64) {
	if a.p == nil {
		return
	}
	if a.Volume > 0 {
		a.lastAudibleVolume = a.Volume
	}
	a.Volume = min(1, max(0, volume))
	if a.Volume > 0 {
		a.lastAudibleVolume = a.Volume
	}
	a.p.SetVolume(a.Volume)
	a.volumeHUD(time.Now())
	a.motion = time.Now()
	a.save()
}
func (a *app) toggleMute() {
	if a.p == nil {
		return
	}
	if a.Volume > 0 {
		a.setPlayerVolume(0)
		return
	}
	volume := a.lastAudibleVolume
	if volume <= 0 {
		volume = .75
	}
	a.setPlayerVolume(volume)
}
