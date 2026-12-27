package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"tonton/internal/fileguard"

	"github.com/egoist/mygo"
)

// Main-thread state; each scan owns an immutable input and never mutates the
// UI's item map. At most one scan is active. Source edits cancel it and
// advance the generation; repeated hints coalesce into one trailing scan.
type libraryScanState struct {
	sources                       librarySources
	snapshot                      libraryIndex
	unavailable                   []string
	unavailableSet                map[string]bool
	indexNeedsRewrite             bool
	previewing                    bool
	previewCount                  int
	previewRoots                  map[string]fileguard.RootRecord
	previewUnavailable            map[string]bool
	generation, revision          uint64
	cancel                        context.CancelFunc
	pending, retryPending, closed bool
	writer                        *libraryIndexWriter
}

func (a *app) publishLibraryIndex(index libraryIndex) {
	oldItems := a.items
	if oldItems == nil {
		oldItems = map[string]film{}
	}
	// Preserve the non-library stream item's title while a URL is active.
	if f, ok := oldItems[""]; ok {
		a.items = make(map[string]film, len(index.Items)+1)
		a.items[""] = f
		maps.Copy(a.items, index.Items)
	} else {
		a.items = maps.Clone(index.Items)
	}
	// A freshly opened local file can be playing before its first probe
	// finishes. Keep its temporary title/details without inventing an
	// indexed path or altering folder trust.
	if a.p != nil && a.now != "" {
		if f, exists := oldItems[a.now]; exists {
			if _, ok := a.items[a.now]; !ok {
				a.items[a.now] = f
			}
		}
	}
	a.paths = slices.Clone(index.Paths)
	for k, f := range oldItems {
		if next, ok := a.items[k]; !ok || f.Art != next.Art || f.Stamp != next.Stamp ||
			a.libraryScan.snapshot.Signatures[k] != index.Signatures[k] {
			a.thumbnails.invalidate(k)
		}
	}
	a.libraryScan.revision++
}

func (a *app) refresh() { a.refreshLibrary(true) }
func (a *app) refreshLibrary(retryIncomplete bool) {
	ls := &a.libraryScan
	if ls.closed {
		return
	}
	if retryIncomplete {
		a.thumbnails.retryMissing()
		if a.thumbnails.worker != nil {
			a.thumbnails.worker.cancelPending()
		}
	}
	sources := newLibrarySources(a.Roots, a.Files)
	if !sources.equal(ls.sources) {
		ls.generation++
		ls.sources = sources
		// Remove a deselected source immediately; this changes only the
		// app-owned snapshot, never media files or user history. It also
		// clears the physical trust before a user re-adds the same path.
		ls.snapshot = filterLibraryIndex(ls.snapshot, sources, a.dir)
		ls.setUnavailable(slices.DeleteFunc(ls.unavailable, func(source string) bool {
			return !slices.Contains(sources.roots, source) && !sources.fileSet[pathMapKey(source)]
		}))
		ls.clearPreview()
		a.publishLibraryIndex(ls.snapshot)
		a.queueIndexWrite(ls.snapshot)
		if ls.cancel != nil {
			ls.cancel()
		}
	}
	if a.scan {
		ls.pending = true
		ls.retryPending = ls.retryPending || retryIncomplete
		return
	}
	a.startLibraryScan(retryIncomplete)
}
func (a *app) startLibraryScan(retryIncomplete bool) {
	ls := &a.libraryScan
	if ls.closed {
		return
	}
	if ls.snapshot.Items == nil {
		ls.snapshot = emptyLibraryIndex()
	}
	ctx, cancel := context.WithCancel(context.Background())
	ls.cancel = cancel
	gen, src, prior, dir := ls.generation, ls.sources, ls.snapshot, a.dir
	a.scan = true
	if a.win == nil {
		// Headless native fixture callers lack a running main event loop.
		// The actual desktop always has a window and background scans.
		result := defaultLibraryScanner().scan(ctx, src, prior, dir, retryIncomplete)
		a.finishLibraryScan(gen, ctx, result)
		cancel()
		return
	}
	go func() {
		scanner := defaultLibraryScanner()
		scanner.preview = func(index libraryIndex, unavailable []string) {
			mygo.RunOnMain(func() { a.acceptLibraryPreview(gen, ctx, index, unavailable) })
		}
		result := scanner.scan(ctx, src, prior, dir, retryIncomplete)
		mygo.RunOnMain(func() {
			defer cancel()
			a.finishLibraryScan(gen, ctx, result)
		})
	}()
}
func (a *app) finishLibraryScan(generation uint64, ctx context.Context, result libraryScanResult) {
	ls := &a.libraryScan
	a.scan = false
	ls.cancel = nil
	if ls.closed {
		return
	}
	if generation == ls.generation && ctx.Err() == nil {
		wasPreview := ls.previewing
		ls.clearPreview()
		if result.err == nil {
			previousNotice := libraryScanResult{unavailable: ls.unavailable}.notice()
			if !slices.Equal(ls.unavailable, result.unavailable) {
				a.thumbnails.retryMissing()
				if a.thumbnails.worker != nil {
					a.thumbnails.worker.cancelPending()
				}
			}
			ls.setUnavailable(result.unavailable)
			if result.changed {
				a.publishLibraryIndex(result.index)
				ls.snapshot = result.index
				a.queueIndexWrite(result.index)
				ls.indexNeedsRewrite = false
			} else {
				if wasPreview {
					a.publishLibraryIndex(ls.snapshot)
				}
				if ls.indexNeedsRewrite && len(result.unavailable) == 0 {
					a.queueIndexWrite(ls.snapshot)
					ls.indexNeedsRewrite = false
				}
			}
			if !ls.indexNeedsRewrite && a.notice == libraryIndexReadWarning {
				a.notice = ""
			}
			if message := result.notice(); message != "" {
				// Do not replace playback-specific errors/conversion text.
				if a.notice == "" || a.notice == previousNotice {
					a.notice = message
				}
			} else if previousNotice != "" && a.notice == previousNotice {
				a.notice = ""
			}
		} else {
			if wasPreview {
				a.publishLibraryIndex(ls.snapshot)
			}
			if !errors.Is(result.err, context.Canceled) && a.notice == "" {
				a.notice = result.notice()
			}
		}
	} else if ls.previewing {
		ls.clearPreview()
		a.publishLibraryIndex(ls.snapshot)
	}
	if ls.pending {
		retry := ls.retryPending
		ls.pending = false
		ls.retryPending = false
		a.startLibraryScan(retry)
	}
	if a.win != nil {
		a.win.Invalidate()
	}
}
func (ls *libraryScanState) clearPreview() {
	ls.previewing = false
	ls.previewCount = 0
	ls.previewRoots = nil
	ls.previewUnavailable = nil
}
func (a *app) acceptLibraryPreview(generation uint64, ctx context.Context, index libraryIndex, unavailable []string) {
	ls := &a.libraryScan
	if ls.closed || generation != ls.generation || ctx.Err() != nil {
		return
	}
	ls.previewing = true
	ls.previewCount = len(index.Paths)
	ls.previewRoots = index.Roots // immutable scanner snapshot
	ls.previewUnavailable = make(map[string]bool, len(unavailable))
	for _, p := range unavailable {
		ls.previewUnavailable[pathMapKey(p)] = true
	}
	a.publishLibraryIndex(index)
	if a.win != nil {
		a.win.Invalidate()
	}
}
func (a *app) queueIndexWrite(index libraryIndex) {
	if a.dir == "" || a.libraryScan.closed || !a.stateHasUsableConfig() {
		return
	}
	if a.libraryScan.writer == nil {
		a.libraryScan.writer = newLibraryIndexWriter(a.dir)
	}
	a.libraryScan.writer.submit(index)
}
func (a *app) closeLibraryWorker() {
	if a.thumbnails.worker != nil {
		a.thumbnails.worker.close()
	}
	ls := &a.libraryScan
	ls.closed = true
	ls.pending = false
	if ls.cancel != nil {
		ls.cancel()
	}
	if ls.writer != nil {
		ls.writer.close(2 * time.Second)
	}
}

func (a *app) mostSpecificLibraryRoot(key string) string {
	best := ""
	for _, root := range a.libraryScan.sources.roots {
		if len(root) > len(best) && fileguard.WithinRoot(root, key) {
			best = root
		}
	}
	return best
}
func (ls *libraryScanState) setUnavailable(paths []string) {
	ls.unavailable = slices.Clone(paths)
	ls.unavailableSet = make(map[string]bool, len(paths))
	for _, p := range paths {
		ls.unavailableSet[pathMapKey(p)] = true
	}
}
func (a *app) libraryPathUnavailable(key string) bool {
	best := a.mostSpecificLibraryRoot(key)
	if unavailable := a.libraryScan.previewUnavailable; unavailable[pathMapKey(key)] || best != "" && unavailable[pathMapKey(best)] {
		return true
	}
	if unavailable := a.libraryScan.unavailableSet; unavailable != nil {
		return unavailable[pathMapKey(key)] || best != "" && unavailable[pathMapKey(best)]
	}
	for _, source := range a.libraryScan.unavailable {
		if fileguard.SamePath(key, source) || best != "" && fileguard.SamePath(best, source) {
			return true
		}
	}
	return false
}

// Explicit local playback can recheck the last trusted root immediately,
// without doing stat work on every visible row. Parent playback code calls
// this before opening a new path. It detects normal mount replacement
// between polls, not adversarial retargeting during a decoder open.
func (a *app) libraryRootTrust(key string) (string, fileguard.RootRecord) {
	root := a.mostSpecificLibraryRoot(key)
	trust, ok := a.libraryScan.snapshot.Roots[root]
	if !ok && a.libraryScan.previewing {
		trust = a.libraryScan.previewRoots[root]
	}
	return root, trust
}
func (a *app) validateLibraryPlaybackPath(key string) error {
	if key == "" || strings.HasPrefix(key, "http://") || strings.HasPrefix(key, "https://") {
		return nil
	}
	if a.libraryPathUnavailable(key) {
		return errors.New("Library source unavailable. Reconnect it or refresh the library.")
	}
	root, old := a.libraryRootTrust(key)
	if root != "" {
		if !fileguard.TrustedDescendant(root, old, key) {
			return errors.New("Library folder or file location changed. Refresh or reconnect the original source.")
		}
	}
	return nil
}

// A latest-snapshot, single background index writer. Writes are ordered:
// a later accepted scan or source removal cannot be overwritten by an
// older worker. Shutdown flushes pending data with a bounded wait, while
// an OS-blocked write cannot freeze the window.
type libraryIndexWriter struct {
	dir        string
	mu         sync.Mutex
	pending    *libraryIndex
	closed     bool
	wake, done chan struct{}
	write      func(string, libraryIndex) error
}

func newLibraryIndexWriter(dir string) *libraryIndexWriter {
	return makeLibraryIndexWriter(dir, writeIndex)
}
func makeLibraryIndexWriter(dir string, write func(string, libraryIndex) error) *libraryIndexWriter {
	w := &libraryIndexWriter{dir: dir, wake: make(chan struct{}, 1), done: make(chan struct{}), write: write}
	go w.run()
	return w
}
func (w *libraryIndexWriter) signal() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}
func (w *libraryIndexWriter) submit(index libraryIndex) {
	w.mu.Lock()
	if !w.closed {
		w.pending = &index
	}
	w.mu.Unlock()
	w.signal()
}
func (w *libraryIndexWriter) run() {
	defer close(w.done)
	for {
		<-w.wake
		for {
			w.mu.Lock()
			next, closed := w.pending, w.closed
			w.pending = nil
			w.mu.Unlock()
			if next == nil {
				if closed {
					return
				}
				break
			}
			if e := w.write(w.dir, *next); e != nil {
				fmt.Fprintln(os.Stderr, "tonton: save index:", e)
			}
		}
	}
}
func (w *libraryIndexWriter) close(timeout time.Duration) {
	w.mu.Lock()
	w.closed = true
	w.mu.Unlock()
	w.signal()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-w.done:
	case <-timer.C:
	}
}
