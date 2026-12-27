package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
	"tonton/internal/fileguard"
)

func TestLibraryProbeSyntheticVideo016(t *testing.T) {
	if _, e := exec.LookPath("ffmpeg"); e != nil {
		t.Skip("ffmpeg unavailable")
	}
	if _, e := exec.LookPath("ffprobe"); e != nil {
		t.Skip("ffprobe unavailable")
	}
	root, dir := t.TempDir(), t.TempDir()
	path := filepath.Join(root, "Synthetic black fixture.mp4")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	// Generated black video, no music, external content, network or
	// protected instrumental/visual material.
	if out, e := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "color=c=black:s=160x90:r=10", "-t", "1", "-an", "-c:v", "mpeg4", "-threads", "1", path).CombinedOutput(); e != nil {
		t.Fatal(e, string(out))
	}
	s := defaultLibraryScanner()
	src := newLibrarySources([]string{root}, nil)
	first := s.scan(ctx, src, emptyLibraryIndex(), dir, false)
	if first.err != nil || len(first.index.Paths) != 1 || first.probed != 1 {
		t.Fatal(first)
	}
	f := first.index.Items[path]
	if f.Seconds < .9 || f.Seconds > 1.1 || !cacheArtPath(dir, f.Art) {
		t.Fatal("actual duration or art missing", f)
	}
	b, e := fileguard.ReadFile(f.Art, maxPosterBytes)
	if e != nil || !validPosterData(b) {
		t.Fatal("generated frame invalid", e)
	}
	if e = writeIndex(dir, first.index); e != nil {
		t.Fatal(e)
	}
	cold, e := readIndex(dir, src)
	if e != nil {
		t.Fatal(e)
	}
	again := s.scan(ctx, src, cold, dir, false)
	if again.err != nil || again.changed || again.probed != 0 || again.reused != 1 {
		t.Fatal("unchanged synthetic file reprobed", again)
	}
	// Removing an app-owned thumbnail causes manual refresh to repair it.
	if e = os.Remove(f.Art); e != nil {
		t.Fatal(e)
	}
	repaired := s.scan(ctx, src, cold, dir, true)
	if repaired.err != nil || repaired.probed != 1 || repaired.index.Items[path].Art == "" {
		t.Fatal("manual art repair failed", repaired)
	}
}
