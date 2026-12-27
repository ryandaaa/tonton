//go:build linux && (amd64 || arm64)

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func blackSubtitleVideo(t *testing.T, d, name string) string {
	t.Helper()
	path := filepath.Join(d, name+".mp4")
	if b, e := exec.Command("ffmpeg", "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=black:s=320x180:r=24", "-t", "12", "-c:v", "libx264", "-preset", "ultrafast", "-threads", "2", path).CombinedOutput(); e != nil {
		t.Fatalf("encode synthetic black video: %s %v", b, e)
	}
	return path
}
func cyanSubtitle(tt *ui.Tester) int {
	im := tt.Image()
	b := im.Bounds()
	n := 0
	for y := b.Min.Y + b.Dy()/4; y < b.Min.Y+b.Dy()*3/4; y++ {
		for x := b.Min.X + b.Dx()/6; x < b.Min.X+b.Dx()*5/6; x++ {
			p := im.RGBAAt(x, y)
			if p.B > 150 && p.G > 120 && int(p.B) > int(p.R)+35 {
				n++
			}
		}
	}
	return n
}
func TestAdvancedEncodedSidecarAndVTT(t *testing.T) {
	advancedTest(t)
	t.Setenv("TONTON_MPV_TEST_SUB_TEXT", "1")
	d := t.TempDir()
	path := blackSubtitleVideo(t, d, "encoding")
	sidecar := filepath.Join(d, "encoding.srt")
	encoded := append([]byte("1\n00:00:01,000 --> 00:00:05,000\nCaf"), 0xe9)
	encoded = append(encoded, []byte(" na")...)
	encoded = append(encoded, 0xef)
	encoded = append(encoded, []byte("ve\n")...)
	if e := os.WriteFile(sidecar, encoded, 0600); e != nil {
		t.Fatal(e)
	}
	a := newApp(d)
	defer a.stop()
	a.SubStyle = normalizedSubtitleAppearance(subtitleAppearance{Size: 44, Position: 55, Color: "#80E8FF", Background: "#00000000", Encoding: "CP1252"})
	a.items[path] = identify(path)
	a.play(path)
	if a.p == nil {
		t.Fatal(a.notice)
	}
	tt := ui.NewTester(a.view, 800, 560)
	p := a.p.(*mpvPlayer)
	waitAdvanced(t, a, tt, "CP1252 exact sidecar selected", func() bool {
		return a.loaded && selectedAdvanced(p, "sub", 0, true) && strings.EqualFold(p.state().subtitleEncoding, "CP1252")
	})
	a.p.Pause()
	a.p.Seek(2500 * time.Millisecond)
	waitAdvanced(t, a, tt, "accented CP1252 decoded and visibly rendered", func() bool {
		return strings.TrimSpace(p.state().testSubtitleText) == "Café naïve" && cyanSubtitle(tt) > 30
	})
	originalSelected := false
	for _, tr := range p.Tracks() {
		if tr.Kind == "sub" && tr.Selected && tr.External && tr.Codec == "subrip" {
			originalSelected = true
		}
	}
	if !originalSelected {
		t.Fatal("original SRT sidecar not selected")
	}
	vtt := filepath.Join(d, "utf8.vtt")
	if e := os.WriteFile(vtt, []byte("WEBVTT\n\n00:00:01.000 --> 00:00:05.000\nPagi, 世界!\n"), 0600); e != nil {
		t.Fatal(e)
	}
	style := a.SubStyle
	style.Encoding = "UTF-8"
	a.updateSubtitleAppearance(style)
	waitAdvanced(t, a, tt, "new encoding actually set", func() bool { return strings.EqualFold(p.state().subtitleEncoding, "UTF-8") })
	if e := a.loadSubtitle(vtt); e != nil {
		t.Fatal(e)
	}
	a.p.Seek(2500 * time.Millisecond)
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("synthetic VTT diag: text=%q encoding=%q pixels=%d selected=%+v renderer=%+v notice=%q", p.state().testSubtitleText, p.state().subtitleEncoding, cyanSubtitle(tt), p.Tracks(), p.Diagnostics(), p.LastNotice())
		}
	})
	waitAdvanced(t, a, tt, "UTF8 VTT decoder and glyph rendered", func() bool {
		return selectedAdvanced(p, "sub", 0, true) && strings.TrimSpace(p.state().testSubtitleText) == "Pagi, 世界!" && cyanSubtitle(tt) > 20
	})
	// Reload may reuse numeric IDs: verify the actual selected codec and
	// external filename/title, not the stale number the SRT previously had.
	vttSelected := false
	for _, tr := range p.Tracks() {
		if tr.Kind == "sub" && tr.Selected && tr.External && tr.Codec == "webvtt" && tr.Title == "utf8.vtt" {
			vttSelected = true
		}
	}
	if !vttSelected {
		t.Fatal("new VTT sidecar not selected")
	}
	a.p.Seek(6500 * time.Millisecond)
	waitAdvanced(t, a, tt, "expired VTT invisible", func() bool {
		return a.p.Position() > 6*time.Second && strings.TrimSpace(p.state().testSubtitleText) == "" && cyanSubtitle(tt) < 10
	})
	// Re-seek backwards must restore the actual decoded cue.
	a.p.Seek(2500 * time.Millisecond)
	waitAdvanced(t, a, tt, "VTT backward seek restored", func() bool {
		return strings.TrimSpace(p.state().testSubtitleText) == "Pagi, 世界!" && cyanSubtitle(tt) > 20
	})
	got, e := os.ReadFile(sidecar)
	if e != nil || string(got) != string(encoded) {
		t.Fatal("source sidecar changed")
	}
}
func TestAdvancedAutomaticSSA(t *testing.T) {
	advancedTest(t)
	d := t.TempDir()
	path := blackSubtitleVideo(t, d, "styled")
	if e := os.WriteFile(filepath.Join(d, "styled.ssa"), []byte(coloredASS), 0600); e != nil {
		t.Fatal(e)
	}
	a, tt, _ := matrixOpen(t, d, path)
	p := a.advanced()
	waitAdvanced(t, a, tt, "SSA sidecar auto selected", func() bool { return selectedAdvanced(p, "sub", 0, true) })
	a.p.Pause()
	a.p.Seek(2500 * time.Millisecond)
	waitAdvanced(t, a, tt, "SSA visibly preserves original green style", func() bool { return a.p.Position() > 2*time.Second && greenSubtitle(tt) > 80 })
}
func TestAdvancedChannelMetadata(t *testing.T) {
	advancedTest(t)
	d := t.TempDir()
	a, tt, _ := matrixOpen(t, d, matrixFixture(t, d, matrixCases[5], "320x180", 18))
	p := a.advanced()
	waitAdvanced(t, a, tt, "actual demuxed channel metadata", func() bool {
		surround, stereo := false, false
		for _, tr := range p.Tracks() {
			if tr.Kind == "audio" {
				surround = surround || tr.Channels == 6
				stereo = stereo || tr.Channels == 2
			}
		}
		return surround && stereo
	})
	for _, tr := range p.Tracks() {
		if tr.Kind == "audio" {
			t.Logf("actual track: %s, %d channels", trackName(tr), tr.Channels)
		}
	}
}

func TestAdvancedOrderedSubtitleMutations(t *testing.T) {
	advancedTest(t)
	t.Setenv("TONTON_MPV_TEST_SUB_TEXT", "1")
	d := t.TempDir()
	video := blackSubtitleVideo(t, d, "track-order")
	srt := filepath.Join(d, "latin.srt")
	vtt := filepath.Join(d, "unicode.vtt")
	latin := append([]byte("1\n00:00:01,000 --> 00:00:05,000\nCaf"), 0xe9)
	latin = append(latin, '\n')
	if e := os.WriteFile(srt, latin, 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(vtt, []byte("WEBVTT\n\n00:00:01.000 --> 00:00:05.000\nPagi, 世界!\n"), 0600); e != nil {
		t.Fatal(e)
	}
	a, tt, _ := matrixOpen(t, d, video)
	p := a.p.(*mpvPlayer)
	a.p.Pause()
	style := normalizedSubtitleAppearance(subtitleAppearance{Size: 44, Position: 55, Color: "#80E8FF", Background: "#00000000", Encoding: "CP1252"})
	attach := func(encoding, path string) {
		t.Helper()
		style.Encoding = encoding
		a.updateSubtitleAppearance(style)
		// No wait between an encoding change, the old-track reload and the
		// new external attachment. Those operations must keep user order.
		if e := a.loadSubtitle(path); e != nil {
			t.Fatal(e)
		}
		a.p.Seek(2500 * time.Millisecond)
	}
	verify := func(codec, text string) {
		t.Helper()
		waitAdvanced(t, a, tt, "latest actual external subtitle", func() bool {
			selected := false
			for _, tr := range p.Tracks() {
				if tr.Kind == "sub" && tr.Selected && tr.External && tr.Codec == codec {
					selected = true
				}
			}
			return selected && strings.TrimSpace(p.state().testSubtitleText) == text && cyanSubtitle(tt) > 20
		})
	}
	attach("CP1252", srt)
	verify("subrip", "Café")
	for range 3 {
		attach("UTF-8", vtt)
		verify("webvtt", "Pagi, 世界!")
		attach("CP1252", srt)
		verify("subrip", "Café")
	}
	// Multiple UI submissions before native state catches up must end at
	// the latest desired external source/encoding, not a stale reload.
	attach("UTF-8", vtt)
	attach("CP1252", srt)
	verify("subrip", "Café")
}

func TestTrackSelectionIdentityRejectsStaleAndAmbiguousIDs(t *testing.T) {
	key := [16]byte{1}
	want := mediaTrack{ID: 1, Kind: "sub", Title: "Example", Codec: "webvtt", External: true, SourceKey: key}
	wrong := want
	wrong.SourceKey = [16]byte{2}
	remapped := want
	remapped.ID = 2
	if got, ok := resolveTrackSelection(want, []mediaTrack{wrong, remapped}); !ok || got.ID != 2 {
		t.Fatal("wrong ID remap", got, ok)
	}
	duplicate := remapped
	duplicate.ID = 3
	if _, ok := resolveTrackSelection(want, []mediaTrack{wrong, remapped, duplicate}); ok {
		t.Fatal("ambiguous source selected")
	}
	if _, ok := resolveTrackSelection(want, []mediaTrack{wrong}); ok {
		t.Fatal("stale ID selected another source")
	}
}
