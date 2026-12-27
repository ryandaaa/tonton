//go:build linux && (amd64 || arm64)

package main

import (
	"image/color"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func rawColor(p *mpvPlayer, x, y float64) color.RGBA {
	p.frameMu.Lock()
	defer p.frameMu.Unlock()
	f := p.displayed
	if f == nil {
		return color.RGBA{}
	}
	return f.RGBAAt(int(x*float64(f.Rect.Dx())), int(y*float64(f.Rect.Dy())))
}
func red(p color.RGBA) bool   { return p.R > 120 && int(p.R) > 2*int(p.G) && int(p.R) > 2*int(p.B) }
func blue(p color.RGBA) bool  { return p.B > 120 && int(p.B) > 2*int(p.R) && int(p.B) > 2*int(p.G) }
func black(p color.RGBA) bool { return p.R < 15 && p.G < 15 && p.B < 15 }
func TestAdvancedVideoFitAspectRotation(t *testing.T) {
	advancedTest(t)
	d := t.TempDir()
	path := filepath.Join(d, "asymmetric.mp4")
	// Original two-color test video, with left red and right blue.
	if b, e := exec.Command("ffmpeg", "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=red:s=320x180:r=24", "-vf", "drawbox=x=160:y=0:w=160:h=180:c=blue:t=fill", "-t", "12", "-c:v", "libx264", "-threads", "2", "-preset", "ultrafast", path).CombinedOutput(); e != nil {
		t.Fatalf("fixture %v %s", e, b)
	}
	a, tt, _ := matrixOpen(t, d, path)
	p := a.p.(*mpvPlayer)
	p.Pause()
	p.Seek(2500 * time.Millisecond)
	waitAdvanced(t, a, tt, "fit letterbox and original asymmetry", func() bool {
		return p.Position() > 2*time.Second && black(rawColor(p, .25, .03)) && red(rawColor(p, .25, .5)) && blue(rawColor(p, .75, .5))
	})
	if !p.SetVideoFill(true) {
		t.Fatal("fill rejected")
	}
	waitAdvanced(t, a, tt, "actual fill removes top black bar", func() bool { return p.VideoView().Fill && red(rawColor(p, .25, .03)) })
	if !p.SetVideoFill(false) || !p.SetVideoAspect("4:3") {
		t.Fatal("aspect rejected")
	}
	waitAdvanced(t, a, tt, "4:3 real side bars", func() bool {
		return !p.VideoView().Fill && p.VideoView().Aspect == "4:3" && black(rawColor(p, .01, .5)) && red(rawColor(p, .25, .5))
	})
	if !p.SetVideoAspect("Original") || !p.SetVideoRotation(90) {
		t.Fatal("rotate rejected")
	}
	waitAdvanced(t, a, tt, "actual rotated asymmetry", func() bool {
		return p.VideoView().Rotation == 90 && red(rawColor(p, .5, .25)) && blue(rawColor(p, .5, .75))
	})
	if !p.SetVideoRotation(0) {
		t.Fatal("reset rejected")
	}
	waitAdvanced(t, a, tt, "actual reset orientation", func() bool {
		return p.VideoView().Rotation == 0 && p.VideoView().Aspect == "Original" && red(rawColor(p, .25, .5)) && blue(rawColor(p, .75, .5))
	})
	if p.SetVideoRotation(15) || p.SetVideoAspect("arbitrary") {
		t.Fatal("invalid video presentation accepted")
	}
}

func TestAdvancedSourceRotationMetadata(t *testing.T) {
	advancedTest(t)
	d := t.TempDir()
	src := filepath.Join(d, "source.mp4")
	if b, e := exec.Command("ffmpeg", "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=red:s=320x180:r=24", "-vf", "drawbox=x=160:y=0:w=160:h=180:c=blue:t=fill", "-t", "12", "-c:v", "libx264", "-threads", "2", "-preset", "ultrafast", src).CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	path := filepath.Join(d, "rotated.mp4")
	if b, e := exec.Command("ffmpeg", "-nostdin", "-loglevel", "error", "-display_rotation", "90", "-i", src, "-map", "0:v:0", "-c", "copy", path).CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	a, tt, _ := matrixOpen(t, d, path)
	p := a.p.(*mpvPlayer)
	p.Pause()
	p.Seek(2500 * time.Millisecond)
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("metadata diagnostics source=%d view=%+v size=%dx%d colors top=%v bottom=%v left=%v right=%v", p.state().sourceRotation, p.VideoView(), p.state().width, p.state().height, rawColor(p, .5, .25), rawColor(p, .5, .75), rawColor(p, .25, .5), rawColor(p, .75, .5))
		}
	})
	waitAdvanced(t, a, tt, "source rotation metadata actual vertical orientation", func() bool {
		base := p.state().sourceRotation
		top, bottom := rawColor(p, .5, .25), rawColor(p, .5, .75)
		return (base == 90 && red(top) && blue(bottom)) || (base == 270 && blue(top) && red(bottom))
	})
	t.Logf("source metadata clockwise angle %d; extra angle %d", p.state().sourceRotation, p.VideoView().Rotation)
	if p.VideoView().Rotation != 0 {
		t.Fatal("source orientation mistaken for user override")
	}
	if !p.SetVideoRotation(180) {
		t.Fatal("manual rotate rejected")
	}
	base := p.state().sourceRotation
	waitAdvanced(t, a, tt, "manual rotation preserves source rotation", func() bool {
		top, bottom := rawColor(p, .5, .25), rawColor(p, .5, .75)
		return p.VideoView().Rotation == 180 && ((base == 90 && blue(top) && red(bottom)) || (base == 270 && red(top) && blue(bottom)))
	})
	if !p.SetVideoRotation(0) {
		t.Fatal("reset rejected")
	}
	waitAdvanced(t, a, tt, "reset restores metadata orientation", func() bool {
		top, bottom := rawColor(p, .5, .25), rawColor(p, .5, .75)
		return p.VideoView().Rotation == 0 && ((base == 90 && red(top) && blue(bottom)) || (base == 270 && blue(top) && red(bottom)))
	})
}
