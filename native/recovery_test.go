package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlaybackFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "video.mkv")
	msg, retry := playbackFailure(path, errors.New("decoder"))
	if retry || !strings.Contains(msg, "not found") {
		t.Fatal(msg, retry)
	}
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	msg, retry = playbackFailure(path, errors.New("missing decoder"))
	if !retry || !strings.Contains(msg, "decoder") {
		t.Fatal(msg, retry)
	}
	msg, retry = playbackFailure("", errors.New("bad network"))
	if retry || !strings.Contains(msg, "Stream") {
		t.Fatal(msg, retry)
	}
}
