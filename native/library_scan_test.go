package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func syntheticVideo(t testing.TB, root, name string) string {
	t.Helper()
	path := filepath.Join(root, name)
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		t.Fatal(e)
	}
	// A metadata-only file fixture. Only the injected probe is used;
	// no copyrighted media or external decoder inputs.
	if e := os.WriteFile(path, []byte("synthetic video candidate"), 0600); e != nil {
		t.Fatal(e)
	}
	return path
}
func fakeLibraryScanner(counter *atomic.Int64) libraryScanner {
	s := defaultLibraryScanner()
	s.inspect = func(ctx context.Context, key, path, dir string, info os.FileInfo) film {
		counter.Add(1)
		f := identify(key)
		f.Seconds = 90
		f.Stamp = info.ModTime().UnixNano()
		f.Art, _ = posterCandidate(key, path)
		return f
	}
	return s
}
func expectScan(t *testing.T, s libraryScanner, sources librarySources, prior libraryIndex, dir string) libraryScanResult {
	t.Helper()
	r := s.scan(context.Background(), sources, prior, dir, false)
	if r.err != nil {
		t.Fatal(r.err)
	}
	return r
}

func TestLibraryScanIncrementalCold016(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	one := syntheticVideo(t, root, "nested/First.mp4")
	two := syntheticVideo(t, root, "Second.MKV")
	poster := strings.TrimSuffix(one, filepath.Ext(one)) + ".jpg"
	if e := os.WriteFile(poster, []byte("fixture poster"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(root, "ignore.txt"), []byte("ignored"), 0600); e != nil {
		t.Fatal(e)
	}
	outside := syntheticVideo(t, t.TempDir(), "outside.mkv")
	_ = os.Symlink(outside, filepath.Join(root, "alias.mkv"))
	_ = os.Symlink(filepath.Dir(outside), filepath.Join(root, "linked"))
	var count atomic.Int64
	s := fakeLibraryScanner(&count)
	sources := newLibrarySources([]string{root}, nil)
	first := expectScan(t, s, sources, emptyLibraryIndex(), dir)
	if len(first.index.Items) != 2 || first.probed != 2 || first.reused != 0 || !first.changed ||
		first.index.Items[one].Art != poster || first.index.Roots[root].Resolved == "" {
		t.Fatal(first)
	}
	again := expectScan(t, s, sources, first.index, dir)
	if again.changed || again.probed != 0 || again.reused != 2 || count.Load() != 2 || !slices.Equal(again.index.Paths, first.index.Paths) {
		t.Fatal("idle scan probed or reordered", again, count.Load())
	}
	if e := writeIndex(dir, first.index); e != nil {
		t.Fatal(e)
	}
	cold, e := readIndex(dir, sources)
	if e != nil {
		t.Fatal(e)
	}
	restored := expectScan(t, s, sources, cold, dir)
	if restored.changed || restored.probed != 0 || restored.reused != 2 {
		t.Fatal("cold scan missed signature cache", restored)
	}
	// A sidecar change without modifying the source video invalidates
	// exactly its metadata/thumbnail record.
	if e := os.WriteFile(poster, []byte("replacement poster fixture"), 0600); e != nil {
		t.Fatal(e)
	}
	sidecar := expectScan(t, s, sources, restored.index, dir)
	if sidecar.probed != 1 || sidecar.reused != 1 || !sidecar.changed ||
		sidecar.index.Signatures[one].PosterStamp.Size == cold.Signatures[one].PosterStamp.Size {
		t.Fatal("sidecar invalidation", sidecar)
	}
	if e := os.WriteFile(two, []byte("changed file size fixture"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.Remove(one); e != nil {
		t.Fatal(e)
	}
	three := syntheticVideo(t, root, "new/Third.webm")
	final := expectScan(t, s, sources, sidecar.index, dir)
	if final.probed != 2 || len(final.index.Paths) != 2 || !slices.Contains(final.index.Paths, three) || slices.Contains(final.index.Paths, one) {
		t.Fatal("changed/deleted/added", final)
	}
}

func TestLibraryRootOfflineReplacement016(t *testing.T) {
	dir := t.TempDir()
	r1, r2 := filepath.Join(dir, "disk"), filepath.Join(dir, "healthy")
	one := syntheticVideo(t, r1, "One.mkv")
	two := syntheticVideo(t, r2, "Two.mp4")
	var count atomic.Int64
	s := fakeLibraryScanner(&count)
	sources := newLibrarySources([]string{r1, r2}, nil)
	first := expectScan(t, s, sources, emptyLibraryIndex(), "")
	physical := first.index.Roots[r1].Physical
	if physical == "" {
		t.Skip("physical root signature unavailable")
	}
	detached := filepath.Join(dir, "detached")
	if e := os.Rename(r1, detached); e != nil {
		t.Fatal(e)
	}
	three := syntheticVideo(t, r2, "Three.avi")
	offline := expectScan(t, s, sources, first.index, "")
	if !slices.Contains(offline.unavailable, r1) || len(offline.index.Items) != 3 || offline.probed != 1 ||
		!slices.Contains(offline.index.Paths, one) || !slices.Contains(offline.index.Paths, three) {
		t.Fatal("offline source lost or healthy source blocked", offline)
	}
	// Persist and cold-open the offline index, then put a completely
	// different directory at the same logical mountpoint.
	config := t.TempDir()
	if e := writeIndex(config, offline.index); e != nil {
		t.Fatal(e)
	}
	cold, e := readIndex(config, sources)
	if e != nil {
		t.Fatal(e)
	}
	replacement := syntheticVideo(t, r1, "Replacement.mp4")
	before := count.Load()
	changed := expectScan(t, s, sources, cold, "")
	if !slices.Contains(changed.unavailable, r1) || count.Load() != before ||
		slices.Contains(changed.index.Paths, replacement) || !slices.Contains(changed.index.Paths, one) ||
		changed.index.Roots[r1].Physical != physical {
		t.Fatal("replacement mount accepted or old reference pruned", changed)
	}
	a := newApp("")
	a.Roots = []string{r1, r2}
	a.libraryScan.sources = sources
	a.libraryScan.snapshot = first.index
	if e := a.validateLibraryPlaybackPath(one); e == nil {
		t.Fatal("explicit play before watcher saw replacement")
	}
	if e := a.validateLibraryPlaybackPath(two); e != nil {
		t.Fatal("healthy path refused", e)
	}
	a.libraryScan.unavailable = changed.unavailable
	if !a.libraryPathUnavailable(one) {
		t.Fatal("offline root not exposed")
	}
	if e := os.Rename(r1, filepath.Join(dir, "parked")); e != nil {
		t.Fatal(e)
	}
	if e := os.Rename(detached, r1); e != nil {
		t.Fatal(e)
	}
	back := expectScan(t, s, sources, changed.index, "")
	if len(back.unavailable) != 0 || back.probed != 0 || !slices.Contains(back.index.Paths, one) {
		t.Fatal("reconnect", back)
	}
	a.libraryScan.snapshot = back.index
	a.libraryScan.unavailable = nil
	if e := a.validateLibraryPlaybackPath(one); e != nil {
		t.Fatal("restored root blocked", e)
	}

	// Explicit remove/re-add clears old trust and records; the new
	// folder can then be intentionally selected without deleting media.
	pruned := filterLibraryIndex(back.index, newLibrarySources([]string{r2}, nil), "")
	if _, ok := pruned.Roots[r1]; ok || slices.Contains(pruned.Paths, one) {
		t.Fatal("remove did not clear trust")
	}
	if e := os.Rename(r1, filepath.Join(dir, "original-returned")); e != nil {
		t.Fatal(e)
	}
	if e := os.Rename(filepath.Join(dir, "parked"), r1); e != nil {
		t.Fatal(e)
	}
	rebound := expectScan(t, s, sources, pruned, "")
	if len(rebound.unavailable) != 0 || !slices.Contains(rebound.index.Paths, replacement) || slices.Contains(rebound.index.Paths, one) {
		t.Fatal("explicit re-add did not accept new folder", rebound)
	}
}

func TestLibraryNestedErrorAndExplicitRetention016(t *testing.T) {
	base := t.TempDir()
	r1, r2 := filepath.Join(base, "partial"), filepath.Join(base, "healthy")
	one := syntheticVideo(t, r1, "a.mkv")
	two := syntheticVideo(t, r1, "nested/b.mkv")
	three := syntheticVideo(t, r2, "c.mkv")
	explicit := syntheticVideo(t, base, "loose.mp4")
	var count atomic.Int64
	s := fakeLibraryScanner(&count)
	src := newLibrarySources([]string{r1, r2}, []string{explicit})
	first := expectScan(t, s, src, emptyLibraryIndex(), "")
	if e := os.Remove(one); e != nil {
		t.Fatal(e)
	}
	if e := os.Remove(explicit); e != nil {
		t.Fatal(e)
	}
	newPath := syntheticVideo(t, r2, "new.mov")
	resolvedR1, e := filepath.EvalSymlinks(r1)
	if e != nil {
		t.Fatal(e)
	}
	s.walk = func(root string, visit fs.WalkDirFunc) error {
		return filepath.WalkDir(root, func(path string, d fs.DirEntry, e error) error {
			if path == filepath.Join(resolvedR1, "nested") {
				return visit(path, d, fs.ErrPermission)
			}
			return visit(path, d, e)
		})
	}
	result := expectScan(t, s, src, first.index, "")
	if !slices.Contains(result.unavailable, r1) || !slices.Contains(result.unavailable, explicit) ||
		len(result.index.Items) != 5 || result.probed != 1 ||
		!slices.Contains(result.index.Paths, one) || !slices.Contains(result.index.Paths, two) ||
		!slices.Contains(result.index.Paths, three) || !slices.Contains(result.index.Paths, newPath) ||
		!slices.Contains(result.index.Paths, explicit) {
		t.Fatal("partial walk or explicit source erased prior records", result)
	}
	s.walk = filepath.WalkDir
	recovered := expectScan(t, s, src, result.index, "")
	if slices.Contains(recovered.index.Paths, one) || !slices.Contains(recovered.index.Paths, explicit) || !slices.Equal(recovered.unavailable, []string{explicit}) {
		t.Fatal("confirmed deletion not pruned or missing explicit lost", recovered)
	}
	removedSource := filterLibraryIndex(recovered.index, newLibrarySources([]string{r1, r2}, nil), "")
	if slices.Contains(removedSource.Paths, explicit) {
		t.Fatal("explicit deselection ignored")
	}
}

func TestLibraryScanLimitsCancellation016(t *testing.T) {
	root := t.TempDir()
	one := syntheticVideo(t, root, "one.mkv")
	var count atomic.Int64
	s := fakeLibraryScanner(&count)
	src := newLibrarySources([]string{root}, nil)
	first := expectScan(t, s, src, emptyLibraryIndex(), "")
	syntheticVideo(t, root, "two.mkv")
	syntheticVideo(t, root, "three.mkv")
	s.maxItems = 2
	limited := s.scan(context.Background(), src, first.index, "", false)
	if !errors.Is(limited.err, errLibraryLimit) || limited.changed || len(limited.index.Items) != 1 || limited.index.Items[one] != first.index.Items[one] {
		t.Fatal("cap truncated index", limited)
	}
	// Trigger cancellation while a bounded metadata worker is active.
	s.maxItems = maxLibraryItems
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{}, 2)
	s.inspect = func(ctx context.Context, key, path, dir string, info os.FileInfo) film {
		started <- struct{}{}
		<-ctx.Done()
		return identify(key)
	}
	done := make(chan libraryScanResult, 1)
	go func() { done <- s.scan(ctx, src, first.index, "", false) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("probe not started")
	}
	cancel()
	select {
	case r := <-done:
		if !errors.Is(r.err, context.Canceled) || r.changed || len(r.index.Items) != 1 {
			t.Fatal("canceled scan published", r)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancel failed to stop bounded probe")
	}
}

func TestLibraryUnstableProbe016(t *testing.T) {
	root := t.TempDir()
	key := syntheticVideo(t, root, "unstable.mp4")
	var count atomic.Int64
	s := fakeLibraryScanner(&count)
	src := newLibrarySources([]string{root}, nil)
	first := expectScan(t, s, src, emptyLibraryIndex(), "")
	if e := os.WriteFile(key, []byte("new media fixture"), 0600); e != nil {
		t.Fatal(e)
	}
	s.inspect = func(ctx context.Context, k, path, dir string, info os.FileInfo) film {
		if e := os.WriteFile(path, []byte("still growing changed fixture"), 0600); e != nil {
			t.Error(e)
		}
		return film{Name: "wrong transient metadata", Stamp: info.ModTime().UnixNano(), Seconds: 9}
	}
	result := expectScan(t, s, src, first.index, "")
	if result.changed || result.index.Items[key] != first.index.Items[key] || result.index.Signatures[key] != first.index.Signatures[key] {
		t.Fatal("changing file overwrote trusted entry", result)
	}
	s = fakeLibraryScanner(&count)
	next := expectScan(t, s, src, result.index, "")
	if !next.changed || next.probed != 1 {
		t.Fatal("unstable file not retried", next)
	}
}

func TestLibraryGenerationAndWriter016(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	key := syntheticVideo(t, root, "one.mp4")
	var count atomic.Int64
	s := fakeLibraryScanner(&count)
	src := newLibrarySources([]string{root}, nil)
	first := expectScan(t, s, src, emptyLibraryIndex(), dir)
	a := newApp(dir)
	a.Roots = []string{root}
	a.libraryScan.sources = src
	a.libraryScan.snapshot = emptyLibraryIndex()
	a.libraryScan.generation = 7
	a.scan = true
	a.finishLibraryScan(6, context.Background(), first)
	if len(a.paths) != 0 || a.libraryScan.writer != nil {
		t.Fatal("stale scan applied or wrote disk")
	}
	a.scan = true
	a.finishLibraryScan(7, context.Background(), first)
	if len(a.paths) != 1 || a.paths[0] != key || a.libraryScan.writer == nil {
		t.Fatal("correct scan not published")
	}
	a.closeLibraryWorker()
	saved, e := readIndex(dir, src)
	if e != nil || len(saved.Paths) != 1 || saved.Paths[0] != key {
		t.Fatal("writer did not flush", saved, e)
	}

	// Block the oldest write, queue two newer accepted generations,
	// then close. Only the oldest in flight and latest coalesced write
	// should be performed, in that order.
	writes := make(chan string, 4)
	release := make(chan struct{})
	w := makeLibraryIndexWriter("", func(_ string, idx libraryIndex) error {
		name := idx.Paths[0]
		writes <- name
		if name == "first" {
			<-release
		}
		return nil
	})
	w.submit(libraryIndex{Paths: []string{"first"}})
	select {
	case x := <-writes:
		if x != "first" {
			t.Fatal(x)
		}
	case <-time.After(time.Second):
		t.Fatal("writer stalled")
	}
	w.submit(libraryIndex{Paths: []string{"middle"}})
	w.submit(libraryIndex{Paths: []string{"latest"}})
	close(release)
	w.close(time.Second)
	select {
	case x := <-writes:
		if x != "latest" {
			t.Fatal("stale write won", x)
		}
	case <-time.After(time.Second):
		t.Fatal("latest write missing")
	}
	select {
	case x := <-writes:
		t.Fatal("extra stale write", x)
	default:
	}
}

func BenchmarkLibraryUnchangedWalk016(b *testing.B) {
	root := b.TempDir()
	for i := range 1000 {
		syntheticVideo(b, root, fmt.Sprintf("%04d/Film%05d.mkv", i/50, i))
	}
	src := newLibrarySources([]string{root}, nil)
	var count atomic.Int64
	s := fakeLibraryScanner(&count)
	base := s.scan(context.Background(), src, emptyLibraryIndex(), "", false)
	if base.err != nil || len(base.index.Items) != 1000 {
		b.Fatal(base.err, len(base.index.Items))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		r := s.scan(context.Background(), src, base.index, "", false)
		if r.err != nil || r.changed || r.probed != 0 || r.reused != 1000 {
			b.Fatal(r.err, r.changed, r.probed, r.reused)
		}
	}
}

func TestLibraryInventoryPreviewGeneration016(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	first := syntheticVideo(t, root, "First.mp4")
	second := syntheticVideo(t, root, "Second.mkv")
	src := newLibrarySources([]string{root}, nil)
	var count atomic.Int64
	s := fakeLibraryScanner(&count)
	a := newApp(dir)
	a.Roots = []string{root}
	a.libraryScan.sources = src
	a.libraryScan.generation = 3
	previewed := 0
	s.preview = func(index libraryIndex, unavailable []string) {
		previewed++
		if len(index.Paths) != 2 || count.Load() != 0 || index.Items[first].Seconds != 0 ||
			index.Items[second].Art != "" || len(index.Signatures) != 0 {
			t.Fatal("preview invented decoded metadata", index, count.Load())
		}
		a.acceptLibraryPreview(2, context.Background(), index, unavailable)
		if len(a.paths) != 0 {
			t.Fatal("stale preview accepted")
		}
		a.acceptLibraryPreview(3, context.Background(), index, unavailable)
		if len(a.paths) != 2 || !a.libraryScan.previewing || len(a.libraryScan.snapshot.Items) != 0 || a.libraryScan.writer != nil {
			t.Fatal("preview altered durable index", a.paths, a.libraryScan.snapshot)
		}
		if e := a.validateLibraryPlaybackPath(first); e != nil {
			t.Fatal("validated preview unavailable", e)
		}
	}
	r := expectScan(t, s, src, emptyLibraryIndex(), dir)
	if previewed != 1 || r.probed != 2 {
		t.Fatal("missing preview or wrong probes", previewed, r)
	}
	// A canceled/superseded generation restores the prior accepted UI;
	// nothing provisional may have reached disk.
	a.libraryScan.generation = 4
	a.finishLibraryScan(3, context.Background(), r)
	if a.libraryScan.previewing || len(a.paths) != 0 || a.libraryScan.writer != nil {
		t.Fatal("stale preview remained")
	}
	a.acceptLibraryPreview(4, context.Background(), r.index, nil)
	a.finishLibraryScan(4, context.Background(), r)
	if a.libraryScan.previewing || len(a.paths) != 2 || a.items[first].Seconds != 90 || a.libraryScan.writer == nil {
		t.Fatal("complete index not adopted")
	}
	a.closeLibraryWorker()
}
