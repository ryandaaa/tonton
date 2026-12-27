package app

import (
	"fmt"
	"github.com/egoist/mygo/ui"

	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestMain(m *testing.M) { register(); os.Exit(m.Run()) }
func TestLibrary(t *testing.T) {
	a := newApp(t.TempDir())
	a.Saved = add(a.Saved, "one")
	a.save()
	if len(newApp(a.dir).Saved) != 1 || identify("Hello.S01E04.mkv").Ep != "S01E04" {
		t.Fatal("library")
	}
}
func TestRender(t *testing.T) {
	a := newApp("")
	for i, n := range []string{"Dune Part Two", "Severance", "The Grand Budapest Hotel", "The Bear", "Interstellar", "Across the Spider-Verse", "Shogun", "Past Lives", "The Batman", "Perfect Days", "Arrival", "Fallen Angels", "The Wild Robot"} {
		k := n + ".mp4"
		im := []string{"big", "a0", "a1", "a2", "a3", "a4", "a5", "a6", "a10", "a8", "a12", "a11", "a13"}[i]
		f := film{Name: n, Art: filepath.Join("../../../tonton", im+".jpg"), Seconds: 7200}
		if i == 1 || i == 3 || i == 6 {
			f.Ep = "S01E04"
		}
		a.items[k] = f
		a.paths = append(a.paths, k)
		if i >= 3 && i <= 7 {
			a.Recent = append(a.Recent, k)
			a.Pos[k] = float64(i) * 730
		}
	}
	tt := ui.NewTester(a.view, 1440, 940)
	shot := func(n string) {
		if os.Getenv("SHOTS") == "" {
			return
		}
		f, e := os.Create("/mnt/data/tonton-native-" + n + ".png")
		if e != nil {
			t.Fatal(e)
		}
		defer f.Close()
		png.Encode(f, tt.Image())
	}
	shot("home")
	start, _ := tt.Find("Details Dune Part Two")
	if e := tt.Click("Menu"); e != nil {
		t.Fatal(e)
	}
	tt.Advance(70 * time.Millisecond)
	mid, _ := tt.Find("Details Dune Part Two")
	tt.Advance(time.Second)
	end, _ := tt.Find("Details Dune Part Two")
	if !(start.X < mid.X && mid.X < end.X) {
		t.Errorf("sidebar motion: %v %v %v", start, mid, end)
	}
	if !a.Wide {
		t.Fatal("sidebar")
	}
	if e := tt.Click("Details Severance"); e != nil {
		t.Fatal(e)
	}
	tt.Advance(80 * time.Millisecond)
	moving, _ := tt.Find("Details Dune Part Two")
	tt.Advance(time.Second)
	settled, _ := tt.Find("Details Dune Part Two")
	if !(end.W > moving.W && moving.W > settled.W) {
		t.Errorf("panel widths %v %v %v", end.W, moving.W, settled.W)
	}
	shot("panel")
	if !a.show {
		t.Fatal("details")
	}
	if e := tt.RightClick("Details Interstellar"); e != nil {
		t.Fatal(e)
	}
	tt.Advance(time.Second)
	shot("menu")
	if !a.opened {
		t.Fatal("context menu")
	}
	if e := tt.Click("Save to My List"); e != nil {
		t.Fatal(e)
	}
	tt.Advance(time.Second)
	if len(a.Saved) != 1 || a.Saved[0] != "Interstellar.mp4" {
		t.Errorf("context action %v", a.Saved)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if e := tt.Click("Library"); e != nil {
		t.Fatal(e)
	}
	tt.Advance(time.Second)
	shot("library")
	if _, ok := tt.Find("Movies"); !ok {
		t.Fatal("missing library filters")
	}
	if e := tt.Click("Runtime"); e != nil {
		t.Fatal(e)
	}
	tt.Advance(time.Second)
	shot("dropdown")
	if e := tt.Click("100 min or less"); e != nil {
		t.Fatal(e)
	}
	if a.limit != 100 {
		t.Error("filter")
	}
	tt.Advance(time.Second)
	if e := tt.Click("Theme"); e != nil {
		t.Fatal(e)
	}
	tt.Click("Home")
	tt.Advance(time.Second)
	shot("light")
	a.Light = false
	a.paths = nil
	a.Recent = nil
	a.Saved = nil
	for _, n := range []string{"Home", "Library", "History", "My List", "Playlists", "Folders", "Settings"} {
		a.nav(n)
		tt = ui.NewTester(a.view, 1280, 800)
		shot("empty-" + n)
		if n == "Home" {
			a.query = "nonexistent"
			tt = ui.NewTester(a.view, 1280, 800)
			shot("empty-Search")
		}
	}

}
func TestMedia(t *testing.T) {
	if os.Getenv("MEDIA") == "" {
		t.Skip()
	}
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, "art"), 0700)
	k := filepath.Join(d, "sample.mp4")
	if b, e := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=12", "-t", "45", "-c:v", "libx264", k).CombinedOutput(); e != nil {
		t.Fatal(string(b))
	}
	info, _ := os.Stat(k)
	f := inspect(k, d, info)
	if f.Art == "" || f.Seconds < 3 {
		t.Fatal(f)
	}
	a := newApp(d)
	a.items[k] = f
	a.paths = []string{k}
	a.play(k)
	if a.p == nil {
		t.Fatal(a.notice)
	}
	p := a.p
	defer a.stop()
	tt := ui.NewTester(a.view, 800, 560)
	for i := 0; i < 80; i++ {
		tt.Advance(5 * time.Millisecond)
		time.Sleep(50 * time.Millisecond)
		if e := p.Err(); e != nil {
			t.Fatal(e)
		}
		if p.Ready() && p.Position() > 100*time.Millisecond {
			fmt.Println(p.Duration(), p.Position())
			if os.Getenv("SHOTS") != "" {
				out, _ := os.Create("/mnt/data/tonton-native-player.png")
				png.Encode(out, tt.Image())
				out.Close()
			}
			if e := tt.Click("Pause"); e != nil {
				t.Fatal(e)
			}
			if p.Playing() {
				t.Fatal("pause failed")
			}
			p.Seek(6 * time.Second)
			time.Sleep(150 * time.Millisecond)
			tt.Advance(5 * time.Millisecond)
			for j := 0; j < 30 && (p.Position() < 5700*time.Millisecond || p.Position() > 6300*time.Millisecond); j++ {
				tt.Advance(5 * time.Millisecond)
				time.Sleep(20 * time.Millisecond)
			}
			if p.Position() < 5700*time.Millisecond || p.Position() > 6300*time.Millisecond {
				t.Fatal("seek failed", p.Position(), p.Err())
			}
			tt.Key(0, ui.KeyEscape)
			if a.p != nil {
				t.Fatal("exit failed")
			}
			return
		}
	}
	t.Fatal("no playback")
}
func TestGroups(t *testing.T) {
	a := newApp("")
	a.nav("Library")
	for _, v := range []string{"One.S01E10.mp4", "One.S01E2.mp4", "Two.S02E05.mkv", "demo.webm"} {
		a.paths = append(a.paths, v)
		a.items[v] = identify(v)
	}
	if len(a.group(a.paths)) != 3 || epIndex("S01E2") >= epIndex("S01E10") || kind(a.items["demo.webm"]) != "Other" {
		t.Fatal("classification")
	}
	tt := ui.NewTester(a.view, 1200, 800)
	if e := tt.Click("Details One"); e != nil || a.series != "One" {
		t.Fatal("episode navigation", e)
	}
}
func TestFormats(t *testing.T) {
	if os.Getenv("MEDIA") == "" {
		t.Skip()
	}
	for _, v := range []struct{ file, codec string }{{"capture.webm", "libvpx-vp9"}, {"portrait.mkv", "libx264"}, {"archive.mkv", "ffv1"}} {
		t.Run(v.codec, func(t *testing.T) {
			d := t.TempDir()
			k := filepath.Join(d, v.file)
			if b, e := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=180x320:rate=12", "-t", "8", "-c:v", v.codec, k).CombinedOutput(); e != nil {
				t.Fatal(string(b))
			}
			a := newApp(d)
			a.items[k] = identify(k)
			check := func(path string) bool {
				a.openVideo(k, path)
				defer a.stop()
				if a.p == nil {
					return false
				}
				tt := ui.NewTester(a.view, 800, 560)
				for i := 0; i < 70; i++ {
					tt.Advance(time.Millisecond * 5)
					if a.p == nil || a.p.Err() != nil {
						return false
					}
					if a.p.Ready() && a.p.Position() > 50*time.Millisecond {
						return true
					}
					time.Sleep(time.Millisecond * 30)
				}
				return false
			}
			ok := check(k)
			t.Log("direct playback", ok)
			if !ok || v.codec == "ffv1" {
				out := filepath.Join(d, "copy.webm")
				if e := compatible(t.Context(), k, out); e != nil {
					t.Fatal(e)
				}
				if !check(out) {
					t.Fatal("copy failed")
				}
				t.Log("copy played")
			}
		})
	}
}
