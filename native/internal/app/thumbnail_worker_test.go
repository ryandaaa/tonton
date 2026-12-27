package app

import (
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
	"tonton/internal/fileguard"

	"github.com/egoist/mygo/ui"
)

func awaitThumbnail(t *testing.T, callbacks <-chan func()) {
	t.Helper()
	select {
	case f := <-callbacks:
		f()
	case <-time.After(8 * time.Second):
		t.Fatal("thumbnail completion timeout")
	}
}
func TestThumbnailWorkerBounded016(t *testing.T) {
	a := newApp("")
	callbacks := make(chan func(), thumbnailPendingMax)
	started := make(chan struct{}, thumbnailPendingMax)
	release := make(chan struct{})
	var active, peak atomic.Int32
	w := newThumbnailWorker(a, func(f func()) { callbacks <- f }, func(j thumbnailJob) (ui.ImageSource, int64) {
		n := active.Add(1)
		for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
		}
		started <- struct{}{}
		<-release
		active.Add(-1)
		return nil, 0
	})
	a.thumbnails.worker = w
	defer w.close()
	for i := 0; i < 40; i++ {
		k := fmt.Sprint(i)
		a.items[k] = film{Art: k + ".png"}
		if a.artVariant(k, false) != nil {
			t.Fatal("cold request blocked/loaded")
		}
	}
	if len(w.pending) != thumbnailPendingMax {
		t.Fatal("pending bound", len(w.pending))
	}
	for range 2 {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatal("worker not started")
		}
	}
	for i := 0; i < 8; i++ {
		a.artVariant("0", false)
	}
	if len(w.pending) != thumbnailPendingMax || peak.Load() != 2 {
		t.Fatal("duplicate or wrong concurrency", peak.Load())
	}
	close(release)
	for range thumbnailPendingMax {
		awaitThumbnail(t, callbacks)
	}
	if len(w.pending) != 0 || peak.Load() != 2 {
		t.Fatal("pending not drained", peak.Load())
	}
	if _, ok := a.thumbnails.cards.lookup("0", "0.png"); !ok {
		t.Fatal("negative result not cached")
	}
}
func TestThumbnailWorkerRealImageAndStale016(t *testing.T) {
	d := t.TempDir()
	a := newApp(d)
	root := filepath.Join(d, "videos")
	if e := os.Mkdir(root, 0700); e != nil {
		t.Fatal(e)
	}
	key := filepath.Join(root, "one.mkv")
	art := filepath.Join(root, "one.png")
	if e := os.WriteFile(art, syntheticPosterPNG(t, 800, 600), 0600); e != nil {
		t.Fatal(e)
	}
	a.Roots = []string{root}
	a.libraryScan.sources = newLibrarySources(a.Roots, nil)
	trust, e := fileguard.CurrentRoot(root)
	if e != nil {
		t.Fatal(e)
	}
	a.libraryScan.snapshot.Roots[root] = trust
	a.items[key] = film{Art: art}
	callbacks := make(chan func(), thumbnailPendingMax)
	w := newThumbnailWorker(a, func(f func()) { callbacks <- f }, nil)
	a.thumbnails.worker = w
	defer w.close()
	if a.artVariant(key, false) != nil {
		t.Fatal("cold render returned synchronously")
	}
	awaitThumbnail(t, callbacks)
	if src := a.artVariant(key, false); src == nil {
		t.Fatal("real asynchronous decode failed")
	}
	a.thumbnails.invalidate(key)
	a.artVariant(key, false)
	a.libraryScan.revision++
	awaitThumbnail(t, callbacks)
	if _, ok := a.thumbnails.cards.lookup(key, art); ok {
		t.Fatal("stale result published")
	}
	// Same path, changed physical root before watcher poll: old root ticket
	// must prohibit reading even a valid replacement sidecar.
	if e := os.Rename(root, root+"-old"); e != nil {
		t.Fatal(e)
	}
	if e := os.Mkdir(root, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(art, syntheticPosterPNG(t, 40, 40), 0600); e != nil {
		t.Fatal(e)
	}
	a.artVariant(key, false)
	awaitThumbnail(t, callbacks)
	if src, ok := a.thumbnails.cards.lookup(key, art); !ok || src != nil {
		t.Fatal("replacement root loaded")
	}
	// Negative entry can recover when user reconnects original and refreshes.
	if e := os.RemoveAll(root); e != nil {
		t.Fatal(e)
	}
	if e := os.Rename(root+"-old", root); e != nil {
		t.Fatal(e)
	}
	a.thumbnails.retryMissing()
	a.artVariant(key, false)
	awaitThumbnail(t, callbacks)
	if a.artVariant(key, false) == nil {
		t.Fatal("reconnected root did not recover")
	}
}
func TestThumbnailWorkerShutdown016(t *testing.T) {
	a := newApp("")
	a.items["k"] = film{Art: "path.png"}
	entered, release := make(chan struct{}), make(chan struct{})
	callbacks := make(chan func(), 1)
	w := newThumbnailWorker(a, func(f func()) { callbacks <- f }, func(j thumbnailJob) (ui.ImageSource, int64) { close(entered); <-release; return nil, 0 })
	a.thumbnails.worker = w
	a.artVariant("k", false)
	<-entered
	a.closeLibraryWorker()
	close(release)
	if len(w.pending) != 0 || w.request(a.thumbnailJob("k", "path.png", false)) {
		t.Fatal("closed worker accepted work")
	}
	select {
	case f := <-callbacks:
		f()
	case <-time.After(50 * time.Millisecond):
	}
	if _, ok := a.thumbnails.cards.lookup("k", "path.png"); ok {
		t.Fatal("closed callback published")
	}
}
func TestFolderGroupsBeforePagination016(t *testing.T) {
	a := newApp(t.TempDir())
	a.page = "Folders"
	for group := 0; group < 33; group++ {
		for i := 0; i < 35; i++ {
			k := filepath.Join(a.dir, fmt.Sprintf("folder-%02d", group), fmt.Sprintf("video-%02d.mkv", i))
			a.paths = append(a.paths, k)
			a.items[k] = film{Name: filepath.Base(k)}
		}
	}
	a.libraryScan.snapshot.Paths = a.paths
	ids := a.visibleLibraryIDs()
	if len(ids) != 33 || filepath.Base(filepath.Dir(ids[30])) != "folder-30" {
		t.Fatal("folders paginated as videos", len(ids))
	}
	tt := ui.NewTester(a.view, 1440, 940)
	if e := tt.Click("Next"); e != nil {
		t.Fatal(e)
	}
	if a.offset != 30 {
		t.Fatal("next offset", a.offset)
	}
	if e := tt.Click("folder-30"); e != nil {
		t.Fatal(e)
	}
	if a.offset != 0 || len(a.visibleLibraryIDs()) != 35 {
		t.Fatal("folder click failed/reset", a.offset, len(a.visibleLibraryIDs()))
	}
	if e := tt.Click("Back to Folders"); e != nil {
		t.Fatal(e)
	}
	if a.offset != 0 || len(a.visibleLibraryIDs()) != 33 {
		t.Fatal("folder back failed")
	}
	siblings := a.folderSiblings(a.paths[31])
	if len(siblings) != 7 || siblings[0] != a.paths[0] {
		t.Fatal("sibling order", siblings)
	}
	a.query = "video-00"
	if len(a.visibleLibraryIDs()) != 33 {
		t.Fatal("query behavior changed")
	}
}

// The headless native view is driven through the exact desktop worker path
// using an injected main-thread dispatcher. Deliberately hold the decoder:
// creating/painting the native scene must still complete (no synchronous
// decode, poster disk read or waiter in cover/details).
func TestThumbnailWorkerNativeColdView016(t *testing.T) {
	a := newApp(t.TempDir())
	a.page = "Library"
	key := filepath.Join(a.dir, "sample.mkv")
	art := filepath.Join(a.dir, "sample.png")
	a.paths = []string{key}
	a.items[key] = film{Name: "Synthetic", Art: art}
	if e := os.WriteFile(art, syntheticPosterPNG(t, 800, 600), 0600); e != nil {
		t.Fatal(e)
	}
	entered, release := make(chan struct{}, 1), make(chan struct{})
	callbacks := make(chan func(), thumbnailPendingMax)
	w := newThumbnailWorker(a, func(f func()) { callbacks <- f }, func(j thumbnailJob) (ui.ImageSource, int64) {
		entered <- struct{}{}
		<-release
		return loadThumbnail(j)
	})
	a.thumbnails.worker = w
	defer w.close()
	tt := ui.NewTester(a.view, 1440, 940)
	if _, ok := tt.Find("Details Synthetic"); !ok {
		t.Fatal("native placeholder not visible while decode blocked")
	}
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("view did not queue artwork")
	}
	if len(w.pending) == 0 {
		t.Fatal("cold native view unexpectedly waited")
	}
	close(release)
	awaitThumbnail(t, callbacks)
	if src := a.artVariant(key, false); src == nil {
		t.Fatal("card bitmap not published")
	}
	tt.Advance(time.Second)
	if _, ok := tt.Find("Details Synthetic"); !ok {
		t.Fatal("native card lost after async completion")
	}
}
