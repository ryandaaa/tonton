//go:build linux && (amd64 || arm64)

package main

import (
	"math"
	"strconv"
	"time"
)

func readMPVChapters(a *mpvAPI, h uintptr) []playbackChapter {
	n := int(min(128, max(0, a.integer(h, "chapter-list/count"))))
	out := make([]playbackChapter, 0, n)
	var last time.Duration
	for i := 0; i < n; i++ {
		prefix := "chapter-list/" + strconv.Itoa(i) + "/"
		at := seconds(a.num(h, prefix+"time"))
		// Keep the native indices but reject malformed non-monotonic times.
		if i > 0 && at < last {
			continue
		}
		out = append(out, playbackChapter{ID: i, At: at, Title: mpvLabel(a.str(h, prefix+"title"))})
		last = at
	}
	return out
}
func readMPVLoop(a *mpvAPI, h uintptr) playbackLoop {
	read := func(name string) (time.Duration, bool) {
		v, e := strconv.ParseFloat(a.str(h, name), 64)
		if e != nil || v < 0 || math.IsInf(v, 0) || math.IsNaN(v) || v > 365*24*3600 {
			return 0, false
		}
		return time.Duration(v * float64(time.Second)), true
	}
	start, hasStart := read("ab-loop-a")
	end, hasEnd := read("ab-loop-b")
	return playbackLoop{Start: start, End: end, HasStart: hasStart, HasEnd: hasEnd}
}
func (p *mpvPlayer) Chapters() []playbackChapter { return p.state().chapters }
func (p *mpvPlayer) SelectChapter(id int) bool {
	for _, ch := range p.Chapters() {
		if ch.ID == id {
			return p.set("chapter", strconv.Itoa(id), "Select chapter")
		}
	}
	return false
}
func (p *mpvPlayer) LoopRange() playbackLoop { return p.state().loopRange }
func (p *mpvPlayer) MarkLoopStart(at time.Duration) bool {
	if at < 0 || p.Duration() <= 0 || at >= p.Duration() {
		return false
	}
	// Clear the old end first, so moving A never unexpectedly loops to
	// an earlier B. Queue both commands together, or neither.
	return p.queueLoopActions(mpvAction{coalesce: "ab-loop-b", description: "Clear loop end", args: []string{"set", "ab-loop-b", "no"}}, mpvAction{coalesce: "ab-loop-a", description: "Set loop start", args: []string{"set", "ab-loop-a", decimal(at.Seconds())}})
}
func (p *mpvPlayer) MarkLoopEnd(at time.Duration) bool {
	l := p.LoopRange()
	if !l.HasStart || at < l.Start+500*time.Millisecond || at > p.Duration() {
		return false
	}
	return p.set("ab-loop-b", decimal(at.Seconds()), "Set loop end")
}
func (p *mpvPlayer) ClearLoopRange() bool {
	return p.queueLoopActions(mpvAction{coalesce: "ab-loop-b", description: "Clear loop end", args: []string{"set", "ab-loop-b", "no"}}, mpvAction{coalesce: "ab-loop-a", description: "Clear loop start", args: []string{"set", "ab-loop-a", "no"}})
}
func (p *mpvPlayer) queueLoopActions(actions ...mpvAction) bool {
	if p.closing.Load() {
		return false
	}
	p.actionMu.Lock()
	defer p.actionMu.Unlock()
	if p.closing.Load() {
		return false
	}
	// Remove pending range requests before adding the new atomic pair.
	clean := make([]mpvAction, 0, len(p.actions)+len(actions))
	for _, a := range p.actions {
		if a.coalesce != "ab-loop-a" && a.coalesce != "ab-loop-b" {
			clean = append(clean, a)
		}
	}
	if len(clean)+len(actions) > 64 {
		return false
	}
	p.actions = append(clean, actions...)
	select {
	case p.commandWake <- struct{}{}:
	default:
	}
	return true
}
func (p *mpvPlayer) StepFrame(back bool) bool {
	command := "frame-step"
	if back {
		command = "frame-back-step"
	}
	if !p.queueAction(mpvAction{description: "Frame step", args: []string{command}}) {
		return false
	}
	p.wantedPause.Store(true)
	return true
}
