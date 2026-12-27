package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMediaTempOwnershipAndRecovery(t *testing.T) {
	if !tempMediaSweepSupported {
		t.Skip("crash sweep not supported")
	}
	dir := t.TempDir()
	now := time.Now()
	stale := func(lease *mediaTemp) {
		t.Helper()
		path := filepath.Dir(lease.path)
		if err := os.Chtimes(path, now.Add(-48*time.Hour), now.Add(-48*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	old, e := createMediaTemp(dir, "video.webm")
	if e != nil {
		t.Fatal(e)
	}
	if err := os.WriteFile(old.path, []byte("owned"), 0600); err != nil {
		t.Fatal(err)
	}
	if !old.validOutput() {
		t.Fatal("valid output rejected")
	}
	stale(old)
	old.closeHandles() // simulated crash: OS closes process lock.
	active, e := createMediaTemp(dir, "audio.mkv")
	if e != nil {
		t.Fatal(e)
	}
	defer active.release()
	stale(active)
	recent, e := createMediaTemp(dir, "video.webm")
	if e != nil {
		t.Fatal(e)
	}
	recent.closeHandles()
	unsafe, e := createMediaTemp(dir, "video.webm")
	if e != nil {
		t.Fatal(e)
	}
	extra := filepath.Join(filepath.Dir(unsafe.path), "user-note")
	if err := os.WriteFile(extra, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	stale(unsafe)
	unsafe.closeHandles()
	original := filepath.Join(dir, "user.mp4")
	if err := os.WriteFile(original, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	swapped, e := createMediaTemp(dir, "audio.mkv")
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Remove(swapped.path); e != nil {
		t.Fatal(e)
	}
	if e = os.Link(original, swapped.path); e != nil {
		t.Fatal(e)
	}
	stale(swapped)
	swapped.closeHandles()
	symlink, e := createMediaTemp(dir, "video.webm")
	if e != nil {
		t.Fatal(e)
	}
	if e = os.Remove(symlink.path); e != nil {
		t.Fatal(e)
	}
	if e = os.Symlink(original, symlink.path); e != nil {
		t.Skip("symlinks unsupported", e)
	}
	stale(symlink)
	symlink.closeHandles()
	legacy := filepath.Join(dir, "compat-legacy.webm")
	if e = os.WriteFile(legacy, []byte("legacy"), 0600); e != nil {
		t.Fatal(e)
	}
	if n := recoverTemporaryMedia(dir, now); n != 1 {
		t.Fatal("unexpected recovered count", n)
	}
	if _, e = os.Stat(old.path); !os.IsNotExist(e) {
		t.Fatal("stale owned file survived", e)
	}
	for _, p := range []string{active.path, recent.path, extra, swapped.path, symlink.path, original, legacy} {
		if _, e = os.Lstat(p); e != nil {
			t.Fatal("protected path removed", p, e)
		}
	}
	if b, e := os.ReadFile(original); e != nil || string(b) != "original" {
		t.Fatal("user data altered")
	}
}
func TestMediaTempRefusesRootSymlinkAndSwappedOutput(t *testing.T) {
	dir, other := t.TempDir(), t.TempDir()
	if e := os.Symlink(other, filepath.Join(dir, tempMediaDir)); e != nil {
		t.Skip("symlinks unsupported", e)
	}
	if lease, e := createMediaTemp(dir, "video.webm"); e == nil {
		lease.release()
		t.Fatal("followed symlink root")
	}
	if n := recoverTemporaryMedia(dir, time.Now()); n != 0 {
		t.Fatal(n)
	}
	d := t.TempDir()
	lease, e := createMediaTemp(d, "video.webm")
	if e != nil {
		t.Fatal(e)
	}
	original := filepath.Join(other, "original")
	if e = os.WriteFile(original, []byte("untouched"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Remove(lease.path); e != nil {
		t.Fatal(e)
	}
	if e = os.Link(original, lease.path); e != nil {
		t.Fatal(e)
	}
	if lease.validOutput() || lease.release() {
		t.Fatal("accepted swapped hardlink")
	}
	if b, e := os.ReadFile(original); e != nil || string(b) != "untouched" {
		t.Fatal("unrelated file changed")
	}
	if _, e = os.Stat(lease.path); e != nil {
		t.Fatal("unrelated link deleted", e)
	}
}

type deferredClosedPlayer struct {
	playbackPlayer
	done chan struct{}
}

func (p *deferredClosedPlayer) ClosedDone() <-chan struct{} { return p.done }

func TestMediaTempRetainedUntilDecoderClosed(t *testing.T) {
	dir := t.TempDir()
	lease, err := createMediaTemp(dir, "video.webm")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(lease.path, []byte("owned output"), 0600); err != nil {
		t.Fatal(err)
	}
	p := &deferredClosedPlayer{done: make(chan struct{})}
	a := &app{temp: lease.path}
	a.tempLease = lease
	a.releaseMediaTemp(p)
	if a.tempLease != nil || a.temp != "" {
		t.Fatal("UI kept retired lease")
	}
	if !lease.validOutput() {
		t.Fatal("lease released before decoder finished")
	}
	close(p.done)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, e := os.Stat(lease.path); os.IsNotExist(e) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("retired lease was not released")
}
