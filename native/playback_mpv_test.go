//go:build linux && (amd64 || arm64)

package main

import (
	"bytes"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func advancedTest(t *testing.T) {
	t.Helper()
	if os.Getenv("MPV_TEST") == "" {
		t.Skip("set MPV_TEST=1 to require real libmpv")
	}
	if !advancedPlaybackAvailable() {
		t.Fatal("libmpv required")
	}
	t.Setenv("TONTON_BACKEND", "mpv")
	// The headless fixture validates track changes, frames and transport,
	// not a physical speaker. Do not silently select this in production.
	t.Setenv("TONTON_MPV_NULL_AUDIO", "1")
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Fatal(err)
	}
}
func selectedAdvanced(p advancedControls, kind string, id int64, external bool) bool {
	for _, tr := range p.Tracks() {
		if tr.Kind == kind && tr.Selected && tr.External == external && (id == 0 || id == tr.ID) {
			return true
		}
	}
	return false
}
func waitAdvanced(t *testing.T, a *app, tt *ui.Tester, label string, f func() bool) {
	t.Helper()
	matrixWait(t, a, tt, 5*time.Second, label, f)
}
func TestAdvancedLiveTrackSwitch(t *testing.T) {
	advancedTest(t)
	d := t.TempDir()
	path := matrixFixture(t, d, matrixCases[5], "320x180", 45)
	original, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	a, tt, _ := matrixOpen(t, d, path)
	p, ok := a.p.(advancedControls)
	if !ok {
		t.Fatal("advanced engine missing")
	}
	waitAdvanced(t, a, tt, "two embedded audio tracks", func() bool {
		n := 0
		for _, tr := range p.Tracks() {
			if tr.Kind == "audio" && !tr.External {
				n++
			}
		}
		return n == 2
	})
	var audioIDs []int64
	for _, tr := range p.Tracks() {
		if tr.Kind == "audio" {
			audioIDs = append(audioIDs, tr.ID)
		}
	}
	before := a.p.Position()
	for i := 0; i < 12; i++ {
		id := audioIDs[i%len(audioIDs)]
		if !p.SelectTrack("audio", id) {
			t.Fatal("select failed", id)
		}
		waitAdvanced(t, a, tt, "live audio selection", func() bool { return selectedAdvanced(p, "audio", id, false) })
		if !a.p.Playing() || a.p != p.(playbackPlayer) {
			t.Fatal("switch stopped or recreated player")
		}
	}
	waitAdvanced(t, a, tt, "playback clock continues", func() bool { return a.p.Position() > before+250*time.Millisecond })
	wav := filepath.Join(d, "external-silent.wav")
	if b, e := exec.Command("ffmpeg", "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo", "-t", "45", "-c:a", "pcm_s16le", wav).CombinedOutput(); e != nil {
		t.Fatal(string(b), e)
	}
	prev := audioIDs[1]
	a.attachAudio(wav)
	if a.notice != "" {
		t.Fatal("external audio not queued", a.notice)
	}
	waitAdvanced(t, a, tt, "external track decoded and selected", func() bool { return selectedAdvanced(p, "audio", 0, true) })
	if a.temp != "" || !a.p.Playing() || a.p != p.(playbackPlayer) {
		t.Fatal("external audio rebuilt/stopped video")
	}
	now, e := os.Stat(path)
	if e != nil || !os.SameFile(original, now) || now.Size() != original.Size() || now.ModTime() != original.ModTime() {
		t.Fatal("original video changed")
	}
	a.originalAudio()
	waitAdvanced(t, a, tt, "original audio restored", func() bool { return selectedAdvanced(p, "audio", prev, false) })
	// User may choose a different embedded language, attach an external
	// track and press Original before the asynchronous attachment finishes.
	wanted := audioIDs[0]
	if !p.SelectTrack("audio", wanted) || !p.AddExternalAudio(wav) || !p.OriginalAudio() {
		t.Fatal("rapid audio requests rejected")
	}
	waitAdvanced(t, a, tt, "ordered audio restore after rapid attachment", func() bool {
		return selectedAdvanced(p, "audio", wanted, false) && p.(*mpvPlayer).state().pendingTrackMutations == 0
	})
	if !p.AudioDelay(.25) {
		t.Fatal("audio sync not queued")
	}
	waitAdvanced(t, a, tt, "audio delay property applied", func() bool { return p.(*mpvPlayer).state().audioDelay > .24 })
	t.Logf("actual backend diagnostics: %+v", p.(*mpvPlayer).Diagnostics())
	if p.SelectTrack("audio", 99999) {
		t.Fatal("accepted nonexistent track")
	}
	a.stop()
	select {
	case <-p.(*mpvPlayer).done:
	case <-time.After(3 * time.Second):
		t.Fatal("advanced decoder did not close")
	}
}

const coloredASS = `[Script Info]
ScriptType: v4.00+
PlayResX: 320
PlayResY: 180
[V4+ Styles]
Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding
Style: Marker,DejaVu Sans,34,&H0000FF00,&H0000FF00,&H00000000,&H00000000,-1,0,0,0,100,100,0,0,1,0,0,8,4,4,8,1
[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
Dialogue: 0,0:00:01.00,0:00:05.00,Marker,,0,0,0,,{\pos(160,30)}TEST
`

func greenSubtitle(tt *ui.Tester) int {
	im := tt.Image()
	bounds := im.Bounds()
	// Ignore the top and bottom UI chrome. ASS positioned well above center.
	n := 0
	for y := bounds.Min.Y + 90; y < bounds.Min.Y+bounds.Dy()/2; y++ {
		for x := bounds.Min.X + bounds.Dx()/4; x < bounds.Min.X+bounds.Dx()*3/4; x++ {
			px := im.RGBAAt(x, y)
			if px.G > 120 && int(px.G) > 2*int(px.R) && int(px.G) > 2*int(px.B) {
				n++
			}
		}
	}
	return n
}
func TestAdvancedStyledSubtitleAndDelay(t *testing.T) {
	advancedTest(t)
	d := t.TempDir()
	ass := filepath.Join(d, "marker.ass")
	if err := os.WriteFile(ass, []byte(coloredASS), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(d, "black.mkv")
	if b, e := exec.Command("ffmpeg", "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=black:s=320x180:r=24", "-i", ass, "-map", "0:v:0", "-map", "1:s:0", "-t", "12", "-c:v", "libx264", "-preset", "ultrafast", "-c:s", "ass", path).CombinedOutput(); e != nil {
		t.Fatal(string(b), e)
	}
	a, tt, _ := matrixOpen(t, d, path)
	p := a.p.(advancedControls)
	waitAdvanced(t, a, tt, "embedded ASS enumerated", func() bool {
		for _, tr := range p.Tracks() {
			if tr.Kind == "sub" && !tr.External {
				return true
			}
		}
		return false
	})
	var id int64
	for _, tr := range p.Tracks() {
		if tr.Kind == "sub" {
			id = tr.ID
		}
	}
	if !p.SelectTrack("sub", id) {
		t.Fatal("select ASS failed")
	}
	a.p.Pause()
	a.p.Seek(2500 * time.Millisecond)
	waitAdvanced(t, a, tt, "original green ASS style and position", func() bool { return a.p.Position() > 2*time.Second && greenSubtitle(tt) > 80 })
	if !p.SubtitleDelay(3) {
		t.Fatal("delay command rejected")
	}
	a.p.Seek(2 * time.Second)
	waitAdvanced(t, a, tt, "delayed subtitle absent", func() bool {
		return a.p.Position() > 1700*time.Millisecond && a.p.Position() < 2300*time.Millisecond && greenSubtitle(tt) < 10
	})
	a.p.Seek(5 * time.Second)
	waitAdvanced(t, a, tt, "delayed subtitle rendered", func() bool { return a.p.Position() > 4500*time.Millisecond && greenSubtitle(tt) > 80 })
	if !p.SubtitleDelay(0) || !p.SelectTrack("sub", 0) {
		t.Fatal("disable failed")
	}
	a.p.Seek(2500 * time.Millisecond)
	waitAdvanced(t, a, tt, "disabled subtitles absent", func() bool {
		return a.p.Position() > 2*time.Second && a.p.Position() < 3*time.Second && greenSubtitle(tt) < 10
	})
	if !p.AddExternalSubtitle(ass) {
		t.Fatal("external ASS failed")
	}
	a.p.Seek(2500 * time.Millisecond)
	waitAdvanced(t, a, tt, "external green ASS selected and displayed", func() bool { return selectedAdvanced(p, "sub", 0, true) && greenSubtitle(tt) > 80 })
	got, e := os.ReadFile(ass)
	if e != nil || !bytes.Equal(got, []byte(coloredASS)) {
		t.Fatal("subtitle source mutated")
	}
	// Turning the style override off is the default and leaves ASS styling intact.
	if !p.SubtitleAppearance(subtitleAppearance{Size: 45, Position: 90, Color: "#FFFFFF", Background: "#00000000", Encoding: "auto"}) {
		t.Fatal("style command refused")
	}
	waitAdvanced(t, a, tt, "actual subtitle appearance properties", func() bool {
		s := p.(*mpvPlayer).state()
		return s.subtitleFontSize == 45 && s.subtitlePosition == 90 && s.subtitleOverride == "no"
	})
}

func TestAdvancedTrackMenus(t *testing.T) {
	advancedTest(t)
	d := t.TempDir()
	path := matrixFixture(t, d, matrixCases[5], "320x180", 30)
	a, tt, _ := matrixOpen(t, d, path)
	p := a.advanced()
	waitAdvanced(t, a, tt, "track list populated", func() bool { return len(p.Tracks()) >= 3 })
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %s: %v; %v", label, err, tt.Texts())
		}
	}
	tt.RightClickAt(740, 240)
	if a.menu != "Audio & subtitles" {
		t.Fatal("menu not opened")
	}
	click("Audio tracks")
	var choice mediaTrack
	for _, tr := range p.Tracks() {
		if tr.Kind == "audio" && !tr.Selected {
			choice = tr
			break
		}
	}
	if choice.ID == 0 {
		t.Fatal("no alternative audio")
	}
	if dir := os.Getenv("TONTON_ENGINE_SCREEN"); dir != "" {
		renderAdvancedScreenshot(t, tt, filepath.Join(dir, "tonton-advanced-audio.png"))
	}
	click(trackName(choice))
	waitAdvanced(t, a, tt, "native menu changed audio", func() bool { return selectedAdvanced(p, "audio", choice.ID, false) })
	tt.Key(0, ui.KeyBracketRight)
	if a.subtitleDelay != 500*time.Millisecond {
		t.Fatal("subtitle shortcut missing")
	}
	tt.Key(ui.Alt, ui.KeyBracketRight)
	if a.audioDelay != 100*time.Millisecond {
		t.Fatal("audio shortcut missing")
	}
	tt.RightClickAt(740, 240)
	click("Subtitle tracks")
	if dir := os.Getenv("TONTON_ENGINE_SCREEN"); dir != "" {
		renderAdvancedScreenshot(t, tt, filepath.Join(dir, "tonton-advanced-subtitles.png"))
	}
	for _, tr := range p.Tracks() {
		if tr.Kind == "sub" {
			click(trackName(tr))
			waitAdvanced(t, a, tt, "native subtitle menu", func() bool { return selectedAdvanced(p, "sub", tr.ID, false) })
			break
		}
	}
	a.stop()
}
func renderAdvancedScreenshot(t *testing.T, tt *ui.Tester, path string) {
	t.Helper()
	f, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	tt.Advance(250 * time.Millisecond)
	if e = png.Encode(f, tt.Image()); e != nil {
		t.Fatal(e)
	}
}

func TestAdvancedHiddenAndResize(t *testing.T) {
	advancedTest(t)
	d := t.TempDir()
	path := matrixFixture(t, d, matrixCases[0], "320x180", 18)
	a, tt, _ := matrixOpen(t, d, path)
	p := a.p.(*mpvPlayer)
	before := p.Position()
	// Exercise the same explicit backend visibility call used by native
	// minimize/hide events, rather than treating a slow redraw as hidden.
	p.SetSurfaceHidden(true)
	time.Sleep(1500 * time.Millisecond)
	if (p.rendererKind == "sw" && p.hiddenSkipped.Load() == 0) || p.Position() < before+700*time.Millisecond {
		t.Fatalf("hidden playback: %v, skips %d", p.Position()-before, p.hiddenSkipped.Load())
	}
	previous := p.frameCount.Load()
	p.SetSurfaceHidden(false)
	tt.SetSize(1117, 701)
	waitAdvanced(t, a, tt, "visible frame after hidden resize", func() bool { return p.frameCount.Load() > previous && !p.staleSurface.Load() })
	target := p.target.Load()
	w, h := int(target>>32), int(target&0xffffffff)
	if w%16 != 0 || w > 1920 || h > 1080 || p.staleSurface.Load() {
		t.Fatalf("bad resumed render size %dx%d", w, h)
	}
	a.p.Pause()
	a.p.Seek(5250 * time.Millisecond)
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("resize diagnostics: %+v, actual marker %d, target %x, stale %v", p.Diagnostics(), matrixMarker(tt), p.target.Load(), p.staleSurface.Load())
			if dir := os.Getenv("TONTON_ENGINE_SCREEN"); dir != "" {
				renderAdvancedScreenshot(t, tt, filepath.Join(dir, "failed-resize.png"))
				p.frameMu.Lock()
				frame := p.displayed
				p.frameMu.Unlock()
				if frame != nil {
					f, e := os.Create(filepath.Join(dir, "failed-resize-raw.png"))
					if e == nil {
						_ = png.Encode(f, frame)
						_ = f.Close()
					}
				}
			}
		}
	})
	waitAdvanced(t, a, tt, "actual marker after resize", func() bool { return a.p.Position() > 5*time.Second && matrixMarker(tt) == 2 })
	a.stop()
	select {
	case <-p.done:
	case <-time.After(3 * time.Second):
		t.Fatal("renderer did not close")
	}
}
func TestAdvancedRepeatedLifecycle(t *testing.T) {
	advancedTest(t)
	d := t.TempDir()
	path := matrixFixture(t, d, matrixCases[0], "320x180", 8)
	a := newApp(d)
	a.items[path] = identify(path)
	for i := 0; i < 6; i++ {
		a.play(path)
		if a.p == nil {
			t.Fatal(a.notice)
		}
		p := a.p.(*mpvPlayer)
		// A fresh tester mirrors a native invalidation after opening a file.
		tt := ui.NewTester(a.view, 800+i*23, 560+i*13)
		waitAdvanced(t, a, tt, "first frame after repeated open", func() bool { return a.loaded && p.Ready() && matrixMarker(tt) >= 0 })
		tt.SetSize(820+i*23, 580+i*13)
		a.stop()
		select {
		case <-p.done:
		case <-time.After(3 * time.Second):
			t.Fatal("decoder leaked after repeated close", i)
		}
	}
}

func TestAdvancedPlaybackInformationMenu(t *testing.T) {
	advancedTest(t)
	d := t.TempDir()
	path := matrixFixture(t, d, matrixCases[0], "320x180", 8)
	a, tt, _ := matrixOpen(t, d, path)
	matrixWait(t, a, tt, 5*time.Second, "actual picture before diagnostics", func() bool { return a.loaded && matrixMarker(tt) == 0 })
	a.p.Pause()
	a.popup("Playback information", "", 720, 180)
	tt.Advance(300 * time.Millisecond)
	if _, ok := tt.Find("Copy information"); !ok {
		t.Fatal("native information menu has no copy action")
	}
	info := playbackInformation(a.p)
	if !strings.Contains(info, "Engine: libmpv") || !strings.Contains(info, "Source: 320 × 180") || strings.Contains(info, path) {
		t.Fatal("invalid actual playback information")
	}
	if dir := os.Getenv("TONTON_ENGINE_SCREEN"); dir != "" {
		renderAdvancedScreenshot(t, tt, filepath.Join(dir, "tonton-playback-information.png"))
	}
}

func TestAdvancedPlayerNoticeDismiss(t *testing.T) {
	advancedTest(t)
	d := t.TempDir()
	a, tt, _ := matrixOpen(t, d, matrixFixture(t, d, matrixCases[0], "320x180", 8))
	matrixWait(t, a, tt, 5*time.Second, "actual picture before nonfatal notice", func() bool { return a.loaded && matrixMarker(tt) == 0 })
	a.p.Pause()
	player := a.p
	a.notice = "Could not attach the selected subtitles. The original video remains open."
	tt.Frame()
	if _, ok := tt.Find("Dismiss notice"); !ok {
		t.Fatal("nonfatal notice has no dismissal")
	}
	if err := tt.Click("Dismiss notice"); err != nil {
		t.Fatal(err)
	}
	if a.notice != "" || a.p != player {
		t.Fatal("dismissal did not preserve the current player")
	}
	if _, ok := tt.Find("Dismiss notice"); ok {
		t.Fatal("dismiss control remained without an error")
	}

	// A private fake preparation state validates the progress view without
	// starting a second conversion worker or changing the source media.
	job := newMediaConversionJob(nil, 120)
	defer func() { a.trackJob = nil; job.cancel() }()
	a.trackJob = &audioPreparationJob{mediaConversionJob: job, id: a.trackID, key: a.now}
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), " "), "Preparing custom audio") {
		t.Fatal("active progress became invisible")
	}
	if _, ok := tt.Find("Dismiss notice"); ok {
		t.Fatal("active conversion progress may not be dismissed")
	}
}
