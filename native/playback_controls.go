package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

func normalizedSubtitleAppearance(v subtitleAppearance) subtitleAppearance {
	if v.Size < 18 || v.Size > 80 {
		v.Size = 40
	}
	if v.Position < 50 || v.Position > 100 {
		v.Position = 92
	}
	if !slices.Contains([]string{"#FFFFFF", "#FFFF00", "#80E8FF"}, v.Color) {
		v.Color = "#FFFFFF"
	}
	if !slices.Contains([]string{"#00000000", "#80000000", "#C8000000"}, v.Background) {
		v.Background = "#C8000000"
	}
	if !slices.Contains([]string{"auto", "UTF-8", "CP1252", "SHIFT_JIS", "GB18030"}, v.Encoding) {
		v.Encoding = "auto"
	}
	return v
}
func (a *app) advanced() advancedControls {
	if p, ok := a.p.(advancedControls); ok {
		return p
	}
	return nil
}
func (a *app) adjustSubtitleDelay(delta time.Duration) {
	a.subtitleDelay = max(-30*time.Second, min(30*time.Second, a.subtitleDelay+delta))
	if p := a.advanced(); p != nil {
		p.SubtitleDelay(a.subtitleDelay.Seconds())
	}
	a.hud.text = fmt.Sprintf("Subtitle delay: %+.1fs", a.subtitleDelay.Seconds())
	a.hud.shown = time.Now()
}
func (a *app) adjustAudioDelay(delta time.Duration) {
	p := a.advanced()
	if p == nil {
		return
	}
	a.audioDelay = max(-30*time.Second, min(30*time.Second, a.audioDelay+delta))
	p.AudioDelay(a.audioDelay.Seconds())
	a.hud.text = fmt.Sprintf("Audio delay: %+.1fs", a.audioDelay.Seconds())
	a.hud.shown = time.Now()
}
func (a *app) updateSubtitleAppearance(v subtitleAppearance) {
	a.SubStyle = normalizedSubtitleAppearance(v)
	if p := a.advanced(); p != nil {
		p.SubtitleAppearance(a.SubStyle)
	}
	a.save()
}
func (a *app) subtitlesOff() {
	a.cues = nil
	a.subtitleIndex = nil
	a.subtitlePath = ""
	a.subtitleDelay = 0
	if p := a.advanced(); p != nil {
		p.SelectTrack("sub", 0)
		p.SubtitleDelay(0)
	}
}
func (a *app) externalAudioSelected() bool {
	if p := a.advanced(); p != nil {
		for _, tr := range p.Tracks() {
			if tr.Kind == "audio" && tr.Selected && tr.External {
				return true
			}
		}
	}
	return a.audioPath != ""
}
func (a *app) pollBackendNotice() {
	p := a.advanced()
	if p == nil {
		return
	}
	msg := p.LastNotice()
	if msg == a.backendNotice {
		return
	}
	a.backendNotice = msg
	if msg == "" {
		return
	}
	if strings.Contains(msg, "failed:") || strings.Contains(msg, "busy;") {
		a.notice = msg
		return
	}
	a.notice = ""
	a.hud.text = msg
	a.hud.shown = time.Now()
}
func trackName(tr mediaTrack) string {
	var parts []string
	if tr.Title != "" {
		parts = append(parts, tr.Title)
	}
	if tr.Language != "" && tr.Language != "und" {
		parts = append(parts, strings.ToUpper(tr.Language))
	}
	if tr.Codec != "" {
		parts = append(parts, strings.ToUpper(tr.Codec))
	}
	if tr.Kind == "audio" && tr.Channels > 0 {
		layout := tr.Layout
		if strings.HasPrefix(strings.ToLower(layout), "unknown") {
			layout = ""
		}
		if layout == "mono" || (layout == "" && tr.Channels == 1) {
			layout = "Mono"
		}
		if layout == "stereo" {
			layout = "Stereo"
		}
		if layout == "" {
			layout = fmt.Sprintf("%dch", tr.Channels)
		}
		parts = append(parts, layout)
	}
	if tr.Kind == "sub" && tr.Forced {
		parts = append(parts, "Forced")
	}
	if len(parts) == 0 {
		parts = append(parts, "Track "+strconv.FormatInt(tr.ID, 10))
	}
	if tr.External {
		parts = append(parts, "External")
	}
	return strings.Join(parts, "  ")
}
func (s screen) trackRow(id, label string, on bool, fn func()) {
	c := s.c
	r := ui.Row(c.Key("track:"+id)).Height(38).Padding(0, 12).Gap(10).Radius(6).AlignItems(ui.Center).Label(label).Focusable().AccessSelected(on).Cursor(ui.CursorPointer).OnClick(fn)
	if r.Hovered() || on {
		r.Background(s.soft)
	}
	r.Children(func() {
		s.txt(label, 14).Grow(1).Basis(0)
		if on {
			ui.Icon(c, icons["Check"]).Size(16, 16).TextColor(s.ink)
		}
	})
}
func (s screen) trackMenu(kind string) {
	a := s.app
	p := a.advanced()
	if p == nil {
		return
	}
	s.trackRow("back", "Back", false, func() { a.popup("Audio & subtitles", "", a.x, a.y) })
	chosen := false
	for _, tr := range p.Tracks() {
		if tr.Kind == kind && tr.Selected {
			chosen = true
		}
	}
	s.trackRow("off", "Off", !chosen, func() {
		if kind == "sub" {
			a.subtitlesOff()
		} else {
			p.SelectTrack(kind, 0)
		}
		a.opened = false
	})
	found := false
	counts := map[string]int{}
	for _, tr := range p.Tracks() {
		if tr.Kind == kind {
			counts[trackName(tr)]++
		}
	}
	for _, tr := range p.Tracks() {
		if tr.Kind != kind {
			continue
		}
		found = true
		label := trackName(tr)
		if counts[label] > 1 {
			label += "  #" + strconv.FormatInt(tr.ID, 10)
		}
		s.trackRow(strconv.FormatInt(tr.ID, 10), label, tr.Selected, func() {
			if !p.SelectTrack(kind, tr.ID) {
				a.notice = "Track is unavailable."
			} else {
				a.notice = ""
				a.backendNotice = ""
			}
			a.opened = false
		})
	}
	if !found {
		s.txt("No tracks available", 13).TextColor(s.mut).Padding(8)
	}
}
func (s screen) syncMenu() {
	a := s.app
	s.menuRow("Back", func() { a.popup("Audio & subtitles", "", a.x, a.y) })
	s.txt(fmt.Sprintf("Subtitle delay  %+.1fs", a.subtitleDelay.Seconds()), 14).Padding(6, 12)
	s.menuRow("Subtitles earlier 0.5s   [", func() { a.adjustSubtitleDelay(-500 * time.Millisecond) })
	s.menuRow("Subtitles later 0.5s   ]", func() { a.adjustSubtitleDelay(500 * time.Millisecond) })
	s.menuRow("Reset subtitle delay", func() { a.adjustSubtitleDelay(-a.subtitleDelay) })
	if a.advanced() != nil {
		s.txt(fmt.Sprintf("Audio delay  %+.1fs", a.audioDelay.Seconds()), 14).Padding(6, 12)
		s.menuRow("Audio earlier 0.1s   Alt [", func() { a.adjustAudioDelay(-100 * time.Millisecond) })
		s.menuRow("Audio later 0.1s   Alt ]", func() { a.adjustAudioDelay(100 * time.Millisecond) })
		s.menuRow("Reset audio delay", func() { a.adjustAudioDelay(-a.audioDelay) })
	}
}
func (s screen) subtitleAppearanceMenu() {
	a := s.app
	v := a.SubStyle
	s.menuRow("Back", func() { a.popup("Audio & subtitles", "", a.x, a.y) })
	s.txt("Text size", 13).TextColor(s.mut).Padding(4, 12)
	for _, n := range []int{28, 40, 54, 68} {
		s.trackRow("size"+strconv.Itoa(n), fmt.Sprintf("%d", n), v.Size == n, func() { v.Size = n; a.updateSubtitleAppearance(v) })
	}
	s.txt("Position", 13).TextColor(s.mut).Padding(4, 12)
	for _, op := range []struct {
		label string
		n     int
	}{{"Lower", 92}, {"Middle", 75}, {"Higher", 55}} {
		s.trackRow("pos"+strconv.Itoa(op.n), op.label, v.Position == op.n, func() { v.Position = op.n; a.updateSubtitleAppearance(v) })
	}
	s.txt("Color", 13).TextColor(s.mut).Padding(4, 12)
	for _, op := range []struct{ label, color string }{{"White", "#FFFFFF"}, {"Yellow", "#FFFF00"}, {"Cyan", "#80E8FF"}} {
		s.trackRow("color"+op.color, op.label, v.Color == op.color, func() { v.Color = op.color; a.updateSubtitleAppearance(v) })
	}
	s.txt("Background", 13).TextColor(s.mut).Padding(4, 12)
	for _, op := range []struct{ label, color string }{{"None", "#00000000"}, {"Translucent", "#80000000"}, {"Dark", "#C8000000"}} {
		s.trackRow("bg"+op.color, op.label, v.Background == op.color, func() { v.Background = op.color; a.updateSubtitleAppearance(v) })
	}
	if a.advanced() != nil {
		s.txt("ASS/SSA", 13).TextColor(s.mut).Padding(4, 12)
		s.trackRow("ass-original", "Original styles", !v.OverrideASS, func() { v.OverrideASS = false; a.updateSubtitleAppearance(v) })
		s.trackRow("ass-override", "Override styles", v.OverrideASS, func() { v.OverrideASS = true; a.updateSubtitleAppearance(v) })
		s.txt("External subtitle encoding", 13).TextColor(s.mut).Padding(4, 12)
		for _, op := range []struct{ label, id string }{{"Automatic", "auto"}, {"UTF-8", "UTF-8"}, {"Western European", "CP1252"}, {"Japanese", "SHIFT_JIS"}, {"Simplified Chinese", "GB18030"}} {
			s.trackRow("encoding"+op.id, op.label, v.Encoding == op.id, func() { v.Encoding = op.id; a.updateSubtitleAppearance(v) })
		}
	}
}

func (s screen) playbackDiagnosticMenu() {
	a := s.app
	s.menuRow("Back", func() { a.popup("Audio & subtitles", "", a.x, a.y) })
	p, ok := a.p.(diagnosticPlayer)
	if !ok {
		return
	}
	d := p.Diagnostics()
	row := func(k, v string) {
		ui.Row(s.c).AlignItems(ui.Center).Gap(8).Padding(6, 10).Children(func() { s.txt(k, 13).TextColor(s.mut).Grow(1); s.txt(v, 13) })
	}
	row("Engine", d.Engine)
	row("Renderer", d.Renderer)
	row("Decoder", d.Hardware)
	w, h := a.p.Size()
	if w > 0 && h > 0 {
		row("Source", fmt.Sprintf("%d × %d", w, h))
	}
	if d.SurfaceWidth > 0 && d.SurfaceHeight > 0 {
		row("Rendered surface", fmt.Sprintf("%d × %d", d.SurfaceWidth, d.SurfaceHeight))
	}
	if out, ok := a.p.(audioOutputControls); ok && out.AudioOutputDriver() != "" {
		row("Audio driver", out.AudioOutputDriver())
	}
	count := func(v int64) string {
		if v < 0 {
			return "Not reported"
		}
		return strconv.FormatInt(v, 10)
	}
	row("Decoder drops", count(d.DecodedDrops))
	row("Output drops", count(d.OutputDrops))
	row("Rendered frames", strconv.FormatUint(d.Rendered, 10))
	row("UI received frames", strconv.FormatUint(d.UIConsumed, 10))
	row("Replaced UI frames", strconv.FormatUint(d.UIReplaced, 10))
	row("Hidden frames skipped", strconv.FormatUint(d.HiddenSkipped, 10))
}
