package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

const tempMediaDir = "temporary-media-v1"
const tempMediaMarker = "owner"
const tempMediaAnchor = "owned-output"
const tempMediaStaleAge = 24 * time.Hour

var tempMediaJobName = regexp.MustCompile(`^job-[0-9a-f]{32}$`)

type mediaTemp struct {
	parent, job        *os.Root
	lock               *os.File
	name, output, path string
	info               os.FileInfo
}

func openTempMediaRoot(dir string, create bool) (*os.Root, error) {
	if dir == "" {
		return nil, errors.New("local app storage unavailable")
	}
	path := filepath.Join(dir, tempMediaDir)
	if create {
		if err := os.Mkdir(path, 0700); err != nil && !os.IsExist(err) {
			return nil, err
		}
	}
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.IsDir() || before.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("unsafe temporary-media directory")
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	after, err := root.Stat(".")
	if err != nil || !os.SameFile(before, after) {
		root.Close()
		return nil, errors.New("temporary-media directory changed")
	}
	return root, nil
}

func tempMarkerText(name, output string) string {
	return "tonton-temp-v1\n" + name + "\n" + output + "\n"
}
func validTempOutput(output string) bool { return output == "video.webm" || output == "audio.mkv" }

func createMediaTemp(dir, output string) (*mediaTemp, error) {
	if !validTempOutput(output) {
		return nil, errors.New("invalid temporary media name")
	}
	root, err := openTempMediaRoot(dir, true)
	if err != nil {
		return nil, err
	}
	// A random directory below the verified private root. The open root
	// checks the newly created directory identity before using it.
	var nonce [16]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		root.Close()
		return nil, err
	}
	name := "job-" + hex.EncodeToString(nonce[:])
	if err = root.Mkdir(name, 0700); err != nil {
		root.Close()
		return nil, err
	}
	path := filepath.Join(root.Name(), name)
	job, err := root.OpenRoot(name)
	if err != nil {
		root.Close()
		return nil, err
	}
	t := &mediaTemp{parent: root, job: job, name: name, output: output, path: filepath.Join(path, output)}
	ok := false
	defer func() {
		if !ok {
			t.abortAllocation()
		}
	}()
	marker, err := job.OpenFile(tempMediaMarker, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	t.lock = marker
	if err = lockTempMedia(marker); err != nil {
		return nil, err
	}
	if _, err = io.WriteString(marker, tempMarkerText(name, output)); err != nil {
		return nil, err
	}
	if err = marker.Sync(); err != nil {
		return nil, err
	}
	f, err := job.OpenFile(output, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	t.info, err = f.Stat()
	closeErr := f.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	// Anchor proves the final path still refers to the exact app-created
	// inode, even after a crash. Nothing can be recovered from a mere name.
	if err = job.Link(output, tempMediaAnchor); err != nil {
		return nil, fmt.Errorf("temporary storage must support hard links: %w", err)
	}
	ok = true
	return t, nil
}

func (t *mediaTemp) closeHandles() {
	if t.lock != nil {
		t.lock.Close()
		t.lock = nil
	}
	if t.job != nil {
		t.job.Close()
		t.job = nil
	}
	if t.parent != nil {
		t.parent.Close()
		t.parent = nil
	}
}

func (t *mediaTemp) abortAllocation() {
	// Only names known to have been created by this fresh allocation.
	if t.job != nil {
		if t.info != nil {
			for _, name := range []string{t.output, tempMediaAnchor} {
				if info, e := t.job.Lstat(name); e == nil && info.Mode().IsRegular() && os.SameFile(info, t.info) {
					_ = t.job.Remove(name)
				}
			}
		}
		if t.lock != nil {
			if old, e := t.lock.Stat(); e == nil {
				if now, e := t.job.Lstat(tempMediaMarker); e == nil && now.Mode().IsRegular() && os.SameFile(old, now) {
					_ = t.job.Remove(tempMediaMarker)
				}
			}
		}
		_ = t.job.Close()
		t.job = nil
	}
	if t.lock != nil {
		t.lock.Close()
		t.lock = nil
	}
	if t.parent != nil {
		_ = t.parent.Remove(t.name)
		t.parent.Close()
		t.parent = nil
	}
}

// Validate the exact marker and regular linked output. Never recurse or
// delete unrelated entries. Any ambiguity leaves the entire job alone.
func validateMediaJob(job *os.Root, name, output string, marker *os.File, owner os.FileInfo) (bool, error) {
	if !tempMediaJobName.MatchString(name) || !validTempOutput(output) {
		return false, nil
	}
	locked, err := marker.Stat()
	if err != nil || !locked.Mode().IsRegular() {
		return false, err
	}
	actual, err := job.Lstat(tempMediaMarker)
	if err != nil || !actual.Mode().IsRegular() || !os.SameFile(locked, actual) {
		return false, err
	}
	b, err := io.ReadAll(io.LimitReader(io.NewSectionReader(marker, 0, 512), 512))
	if err != nil || string(b) != tempMarkerText(name, output) {
		return false, err
	}
	f, err := job.Open(".")
	if err != nil {
		return false, err
	}
	entries, err := f.ReadDir(5)
	f.Close()
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	if len(entries) != 3 {
		return false, nil
	}
	for _, e := range entries {
		if e.Name() != tempMediaMarker && e.Name() != output && e.Name() != tempMediaAnchor {
			return false, nil
		}
	}
	out, err := job.Lstat(output)
	if err != nil || !out.Mode().IsRegular() {
		return false, err
	}
	anchor, err := job.Lstat(tempMediaAnchor)
	if err != nil || !anchor.Mode().IsRegular() || !os.SameFile(out, anchor) {
		return false, err
	}
	if owner != nil && !os.SameFile(owner, out) {
		return false, nil
	}
	return true, nil
}
func (t *mediaTemp) validPath(nonempty bool) bool {
	if t == nil || t.job == nil || t.lock == nil {
		return false
	}
	ok, _ := validateMediaJob(t.job, t.name, t.output, t.lock, t.info)
	if !ok {
		return false
	}
	// FFmpeg and the backend use this absolute path, so ensure it still
	// names the file rooted in our original job directory.
	info, err := os.Lstat(t.path)
	return err == nil && info.Mode().IsRegular() && os.SameFile(t.info, info) && (!nonempty || info.Size() > 0)
}

func (t *mediaTemp) validOutput() bool { return t.validPath(true) }

func (t *mediaTemp) release() bool {
	if t == nil || t.job == nil || t.parent == nil || t.lock == nil {
		return false
	}
	defer t.closeHandles()
	ok, _ := validateMediaJob(t.job, t.name, t.output, t.lock, t.info)
	if !ok {
		return false
	}
	// Remove only the known owned hardlinks, then its marker and empty
	// directory. If interrupted the partial job remains conservative residue.
	if t.job.Remove(t.output) != nil || t.job.Remove(tempMediaAnchor) != nil {
		return false
	}
	if t.job.Remove(tempMediaMarker) != nil {
		return false
	}
	_ = t.lock.Close()
	t.lock = nil
	prior, err := t.job.Stat(".")
	_ = t.job.Close()
	t.job = nil
	current, e := t.parent.Lstat(t.name)
	return err == nil && e == nil && current.IsDir() && os.SameFile(prior, current) && t.parent.Remove(t.name) == nil
}

// Sweep only complete, verified, unlocked old jobs in the dedicated root.
// Never walk directories outside this root or remove old global /tmp names.
// Platforms without an advisory crash-lock skip sweeping entirely.
func recoverTemporaryMedia(dir string, now time.Time) int {
	if !tempMediaSweepSupported {
		return 0
	}
	root, err := openTempMediaRoot(dir, false)
	if err != nil {
		return 0
	}
	defer root.Close()
	f, err := root.Open(".")
	if err != nil {
		return 0
	}
	entries, err := f.ReadDir(257)
	f.Close()
	if err != nil && !errors.Is(err, io.EOF) {
		return 0
	}
	count := 0
	for _, entry := range entries {
		name := entry.Name()
		if !tempMediaJobName.MatchString(name) || !entry.IsDir() {
			continue
		}
		before, e := root.Lstat(name)
		if e != nil || !before.IsDir() || now.Sub(before.ModTime()) < tempMediaStaleAge {
			continue
		}
		job, e := root.OpenRoot(name)
		if e != nil {
			continue
		}
		actual, e := job.Stat(".")
		if e != nil || !os.SameFile(before, actual) {
			job.Close()
			continue
		}
		info, e := job.Lstat(tempMediaMarker)
		if e != nil || !info.Mode().IsRegular() {
			job.Close()
			continue
		}
		marker, e := job.OpenFile(tempMediaMarker, os.O_RDWR, 0)
		if e != nil {
			job.Close()
			continue
		}
		if e = lockTempMedia(marker); e != nil {
			marker.Close()
			job.Close()
			continue
		}
		output := ""
		for _, candidate := range []string{"video.webm", "audio.mkv"} {
			if ok, _ := validateMediaJob(job, name, candidate, marker, nil); ok {
				output = candidate
				break
			}
		}
		if output == "" {
			marker.Close()
			job.Close()
			continue
		}
		// Keep root open across sweeps; this lease owns only the job handles.
		if job.Remove(output) == nil && job.Remove(tempMediaAnchor) == nil && job.Remove(tempMediaMarker) == nil {
			marker.Close()
			job.Close()
			if current, e := root.Lstat(name); e == nil && current.IsDir() && os.SameFile(before, current) && root.Remove(name) == nil {
				count++
			}
		} else {
			marker.Close()
			job.Close()
		}
	}
	return count
}

func (a *app) releaseMediaTemp(p playbackPlayer) {
	lease := a.tempLease
	a.tempLease, a.temp = nil, ""
	if lease == nil {
		return
	}
	if closing, ok := p.(asynchronousClosePlayer); ok {
		done := closing.ClosedDone()
		select {
		case <-done:
		default:
			// No UI state is captured: the retired decoder owns its lease
			// until actual native completion, even if Close timed out.
			go func() { <-done; lease.release() }()
			return
		}
	}
	lease.release()
}
