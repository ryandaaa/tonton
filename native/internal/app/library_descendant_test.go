package app

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"tonton/internal/fileguard"
)

func TestLibraryDescendantDirectoryRearrangement(t *testing.T) {
	base := t.TempDir()
	actual := filepath.Join(base, "collection")
	album := filepath.Join(actual, "album")
	other := filepath.Join(base, "other-folder")
	for _, d := range []string{album, other} {
		if e := os.MkdirAll(d, 0700); e != nil {
			t.Fatal(e)
		}
	}
	alias := filepath.Join(base, "selected")
	if e := os.Symlink(actual, alias); e != nil {
		t.Skip("symlink unavailable", e)
	}
	for _, p := range []string{filepath.Join(album, "clip.mp4"), filepath.Join(other, "clip.mp4")} {
		if e := os.WriteFile(p, []byte("synthetic file"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	for _, p := range []string{filepath.Join(album, "clip.jpg"), filepath.Join(other, "clip.jpg")} {
		if e := os.WriteFile(p, []byte("synthetic sidecar"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	video := filepath.Join(alias, "album", "clip.mp4")
	art := filepath.Join(alias, "album", "clip.jpg")
	trust, e := fileguard.CurrentRoot(alias)
	if e != nil {
		t.Fatal(e)
	}
	if !fileguard.TrustedDescendant(alias, trust, video) {
		t.Fatal("explicitly selected symlink root should retain normal descendants")
	}
	if b, e := fileguard.ReadIndexedFile(alias, trust, art, 1024); e != nil || string(b) != "synthetic sidecar" {
		t.Fatalf("valid indexed sidecar rejected: %v", e)
	}
	a := newApp(t.TempDir())
	a.Roots = []string{alias}
	a.libraryScan.sources = newLibrarySources(a.Roots, nil)
	a.libraryScan.snapshot.Roots[alias] = trust
	a.items[video] = film{Name: "Synthetic", Art: art}
	if e := a.validateLibraryPlaybackPath(video); e != nil {
		t.Fatal(e)
	}
	// Normal filesystem reorganization between index and playback:
	// a directory is moved and a different folder is linked in its place.
	if e := os.Rename(album, filepath.Join(actual, "album-old")); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(other, album); e != nil {
		t.Fatal(e)
	}
	if fileguard.TrustedDescendant(alias, trust, video) {
		t.Fatal("changed descendant accepted")
	}
	if e := a.validateLibraryPlaybackPath(video); e == nil {
		t.Fatal("playback guard failed to detect folder rearrangement")
	}
	if _, e := fileguard.ReadIndexedFile(alias, trust, art, 1024); e == nil {
		t.Fatal("changed sidecar location accepted")
	}
	if j := a.thumbnailJob(video, art, false); j.rootMatches() {
		t.Fatal("thumbnail guard accepted changed source")
	}
}
func TestLibraryProbeNormalDirectoryMove(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	album := filepath.Join(root, "album")
	if e := os.MkdirAll(album, 0700); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(album, "clip.mp4")
	if e := os.WriteFile(path, []byte("synthetic fixture"), 0600); e != nil {
		t.Fatal(e)
	}
	s := defaultLibraryScanner()
	// Move the directory between inventory collection and the probing
	// stage. The prior source is kept, no new metadata read is attempted.
	s.walk = func(p string, fn fs.WalkDirFunc) error {
		if e := filepath.WalkDir(p, fn); e != nil {
			return e
		}
		return os.Rename(album, filepath.Join(root, "renamed"))
	}
	probes := 0
	s.inspect = func(ctx context.Context, k, p, dir string, st os.FileInfo) film { probes++; return identify(k) }
	r := s.scan(context.Background(), newLibrarySources([]string{root}, nil), emptyLibraryIndex(), base, false)
	if r.err != nil {
		t.Fatal(r.err)
	}
	if probes != 0 || r.probed != 0 {
		t.Fatal("probe read from moved directory")
	}
	if _, ok := r.index.Items[path]; ok {
		t.Fatal("moved path was committed to index")
	}
}

func TestAutomaticSubtitleOnlyRegularCompanion(t *testing.T) {
	d := t.TempDir()
	video := filepath.Join(d, "clip.mp4")
	if err := os.WriteFile(video, []byte("synthetic video"), 0600); err != nil {
		t.Fatal(err)
	}
	external := filepath.Join(d, "separate.srt")
	if err := os.WriteFile(external, []byte("1\n00:00:01,000 --> 00:00:03,000\nsynthetic subtitle\n"), 0600); err != nil {
		t.Fatal(err)
	}
	sidecar := filepath.Join(d, "clip.srt")
	if err := os.Symlink(external, sidecar); err != nil {
		t.Skip("symlink unavailable", err)
	}
	a := newApp(t.TempDir())
	a.loadSidecar(video)
	if a.subtitlePath != "" || len(a.cues) != 0 {
		t.Fatal("automatic companion followed a link")
	}
	// Choosing a regular subtitle explicitly remains supported.
	if e := a.loadSubtitle(external); e != nil || a.subtitlePath != external {
		t.Fatal("explicit local subtitle refused", e)
	}
}
