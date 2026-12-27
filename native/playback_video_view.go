package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

type videoViewState struct {
	Fill     bool
	Rotation int
	Aspect   string
}

const (
	videoQualityAuto = iota
	videoQualityPerformance
	videoQualityFull
)

var videoQualityNames = []string{"Auto (up to 1080p)", "Performance (up to 720p)", "Full display (up to 4K)"}

type videoQualityControls interface {
	RenderQuality() int
	SetRenderQuality(int) bool
}
type videoViewControls interface {
	VideoView() videoViewState
	SetVideoFill(bool) bool
	SetVideoRotation(int) bool
	SetVideoAspect(string) bool
}

var videoAspects = []string{"Original", "4:3", "16:9", "21:9"}

func videoAspectLabel(value string) string {
	if value == "" || value == "no" || value == "-1" {
		return "Original"
	}
	aspect, err := strconv.ParseFloat(value, 64)
	if err != nil {
		if a, b, ok := strings.Cut(value, ":"); ok {
			x, e1 := strconv.ParseFloat(a, 64)
			y, e2 := strconv.ParseFloat(b, 64)
			if e1 == nil && e2 == nil && y > 0 {
				aspect = x / y
				err = nil
			}
		}
	}
	if err != nil || math.IsNaN(aspect) || math.IsInf(aspect, 0) || aspect <= 0 {
		return "Original"
	}
	for _, v := range []struct {
		name  string
		ratio float64
	}{{"4:3", 4. / 3}, {"16:9", 16. / 9}, {"21:9", 21. / 9}} {
		if math.Abs(aspect-v.ratio) < .015 {
			return v.name
		}
	}
	return "Custom"
}
func (s screen) videoViewMenu() {
	a := s.app
	p, ok := a.p.(videoViewControls)
	if !ok {
		return
	}
	v := p.VideoView()
	s.menuRow("Back", func() { a.popup("Playback tools", "", a.x, a.y) })
	s.trackRow("fit", "Fit", !v.Fill, func() {
		if !p.SetVideoFill(false) {
			a.notice = "Fit unavailable."
		}
	})
	s.trackRow("fill", "Fill", v.Fill, func() {
		if !p.SetVideoFill(true) {
			a.notice = "Fill unavailable."
		}
	})
	s.menuRow("Aspect  "+v.Aspect, func() { a.popup("Video aspect", "", a.x, a.y) })
	if _, ok := a.p.(videoQualityControls); ok {
		s.menuRow("Resolution", func() { a.popup("Render quality", "", a.x, a.y) })
	}
	s.menuRow("Rotate left  90°", func() {
		if !p.SetVideoRotation((p.VideoView().Rotation + 270) % 360) {
			a.notice = "Rotation unavailable."
		}
	})
	s.menuRow("Rotate right  90°", func() {
		if !p.SetVideoRotation((p.VideoView().Rotation + 90) % 360) {
			a.notice = "Rotation unavailable."
		}
	})
	if v.Rotation != 0 {
		s.menuRow(fmt.Sprintf("Reset rotation (%d°)", v.Rotation), func() { p.SetVideoRotation(0) })
	}
}
func (s screen) videoAspectMenu() {
	a := s.app
	p, ok := a.p.(videoViewControls)
	if !ok {
		return
	}
	s.menuRow("Back", func() { a.popup("Video view", "", a.x, a.y) })
	for _, v := range videoAspects {
		s.trackRow("aspect:"+v, v, p.VideoView().Aspect == v, func() {
			if !p.SetVideoAspect(v) {
				a.notice = "Aspect unavailable."
			}
		})
	}
}

// The same preference drives Settings, the live native menu, and the next
// decoder. Keep Auto as the backward-compatible default for old profiles.
func (a *app) selectRenderQuality(mode int) bool {
	if mode < videoQualityAuto || mode > videoQualityFull {
		return false
	}
	if p, ok := a.p.(videoQualityControls); ok && !p.SetRenderQuality(mode) {
		return false
	}
	a.RenderQuality = mode
	a.save()
	return true
}

func (s screen) videoQualityMenu() {
	a := s.app
	player := a.p
	p, ok := player.(videoQualityControls)
	if !ok {
		return
	}
	s.menuRow("Back", func() { a.popup("Video view", "", a.x, a.y) })
	for i, label := range videoQualityNames {
		s.trackRow("quality:"+strconv.Itoa(i), label, p.RenderQuality() == i, func() {
			if a.p != player || !a.selectRenderQuality(i) {
				a.notice = "Resolution unavailable."
			}
		})
	}
}
