//go:build linux && (amd64 || arm64)

package main

import (
	"slices"
	"strconv"
)

func readVideoView(a *mpvAPI, h uintptr) videoViewState {
	return videoViewState{Fill: a.num(h, "panscan") >= .5, Rotation: (int(a.integer(h, "video-rotate"))%360 + 360) % 360, Aspect: videoAspectLabel(a.str(h, "video-aspect-override"))}
}
func (p *mpvPlayer) VideoView() videoViewState { return p.state().videoView }
func (p *mpvPlayer) SetVideoFill(fill bool) bool {
	v := "0"
	if fill {
		v = "1"
	}
	return p.set("panscan", v, "Video fit")
}
func swRotationFilter(degrees int) string {
	switch degrees {
	case 90:
		return "lavfi=[transpose=clock]"
	case 180:
		return "lavfi=[hflip,vflip]"
	case 270:
		return "lavfi=[transpose=cclock]"
	}
	return ""
}
func (p *mpvPlayer) SetVideoRotation(degrees int) bool {
	if degrees < 0 || degrees >= 360 || degrees%90 != 0 {
		return false
	}
	if p.rendererKind == "sw" {
		// Apply the extra user angle on top of original source metadata
		// before software rendering (native rotation is unsafe on 0.40).
		angle := (p.state().sourceRotation + degrees) % 360
		return p.queueAction(mpvAction{coalesce: "video-rotation", description: "Video rotation " + strconv.Itoa(degrees), args: []string{"vf", "set", swRotationFilter(angle)}})
	}
	return p.set("video-rotate", strconv.Itoa(degrees), "Video rotation")
}

func (p *mpvPlayer) SetVideoAspect(aspect string) bool {
	if !slices.Contains(videoAspects, aspect) {
		return false
	}
	if aspect == "Original" {
		aspect = "no"
	}
	return p.set("video-aspect-override", aspect, "Video aspect")
}

func (p *mpvPlayer) RenderQuality() int { return int(p.quality.Load()) }
func (p *mpvPlayer) SetRenderQuality(mode int) bool {
	if mode < videoQualityAuto || mode > videoQualityFull || p.closing.Load() {
		return false
	}
	if old := p.quality.Swap(int32(mode)); old != int32(mode) {
		p.requestRedraw()
		if notify := p.frameNotifier.Load(); notify != nil {
			(*notify)()
		}
	}
	return true
}
