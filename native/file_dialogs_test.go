package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type dialogAdvancedFake struct {
	playbackPlayer
	advancedControls
}

func TestMediaDialogOptions(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	movieDir := filepath.Join(root, "movie")
	for _, path := range []string{source, movieDir} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	movie := filepath.Join(movieDir, "movie.MKV")
	if err := os.WriteFile(movie, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	a := newApp("")
	a.Roots = []string{source, filepath.Join(root, "missing")}
	a.now = "https://example.invalid/secret.mp4"
	if got := a.mediaDialogDirectory(); got != source {
		t.Fatalf("default = %q want %q", got, source)
	}
	a.libraryScan.setUnavailable([]string{source})
	if got := a.mediaDialogDirectory(); got != "" {
		t.Fatalf("known unavailable source chosen: %q", got)
	}
	a.libraryScan.setUnavailable(nil)
	a.now = movie
	note := filepath.Join(root, "note.txt")
	if err := os.WriteFile(note, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	batch := []string{source, movie, note, filepath.Join(root, "missing.mp4")}
	if got := a.libraryDialogPaths(batch, false); !slices.Equal(got, []string{movie}) {
		t.Fatalf("video selection: %v", got)
	}
	if got := a.libraryDialogPaths(batch, true); !slices.Equal(got, []string{source}) {
		t.Fatalf("folder selection: %v", got)
	}
	opts := a.videoDialogOptions("Open video", false)
	if opts.DefaultPath != movieDir || !opts.Multiple || opts.Directory || len(opts.Filters) != 2 {
		t.Fatalf("video dialog: %#v", opts)
	}
	for _, ext := range videoExtensions {
		if !videoFile("movie."+ext) || !videoFile("movie."+strings.ToUpper(ext)) ||
			!slices.Contains(opts.Filters[0].Extensions, ext) || !slices.Contains(opts.Filters[0].Extensions, strings.ToUpper(ext)) {
			t.Fatalf("filter and scanner disagree: %s", ext)
		}
	}
	if videoFile("note.txt") || !slices.Contains(opts.Filters[1].Extensions, "*") {
		t.Fatal("unknown files bypassed validation or no escape filter")
	}
	opts = a.videoDialogOptions("Add folder", true)
	if !opts.Directory || opts.Multiple || len(opts.Filters) != 0 {
		t.Fatalf("folder dialog: %#v", opts)
	}
	opts = a.subtitleDialogOptions()
	if len(opts.Filters) != 2 || !slices.Contains(opts.Filters[0].Extensions, "SRT") || !slices.Contains(opts.Filters[0].Extensions, "VTT") || slices.Contains(opts.Filters[0].Extensions, "ASS") {
		t.Fatalf("System subtitle filters: %#v", opts)
	}
	a.p = &dialogAdvancedFake{}
	opts = a.subtitleDialogOptions()
	if !slices.Contains(opts.Filters[0].Extensions, "ASS") || !slices.Contains(opts.Filters[0].Extensions, "SSA") {
		t.Fatalf("Advanced subtitle filters: %#v", opts)
	}
	opts = a.audioDialogOptions()
	for _, ext := range []string{"wav", "flac", "ac3", "dts", "mka"} {
		if !slices.Contains(opts.Filters[0].Extensions, ext) {
			t.Fatalf("missing audio filter %s", ext)
		}
	}
	a.now = ""
	a.Roots = nil
	a.Files = []string{filepath.Join(root, "missing.mkv"), movie}
	if got := a.mediaDialogDirectory(); got != movieDir {
		t.Fatalf("file fallback = %q", got)
	}
	a.Files = nil
	a.chosen = "relative.mp4"
	if got := a.mediaDialogDirectory(); got != "" {
		t.Fatalf("nonlocal fallback = %q", got)
	}
}
