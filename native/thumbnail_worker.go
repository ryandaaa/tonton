package main

import (
	"context"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const thumbnailWorkers = 2

// Include in-flight jobs and completions awaiting main-thread publication,
// not merely buffered channel slots.
const thumbnailPendingMax = 12

type thumbnailJobID struct {
	key   string
	large bool
}
type thumbnailJob struct {
	thumbnailJobID
	art, dir, root    string
	allowed, cacheArt bool
	trust             libraryRootRecord
	revision          uint64
}

func (a *app) thumbnailJob(k, art string, large bool) thumbnailJob {
	j := thumbnailJob{thumbnailJobID: thumbnailJobID{k, large}, art: art, dir: a.dir, revision: a.libraryScan.revision}
	j.cacheArt = cacheArtPath(a.dir, art)
	j.allowed = (a.dir == "" || allowedFilmArt(a.dir, k, art)) && (!a.libraryPathUnavailable(k) || j.cacheArt)
	if !j.cacheArt {
		j.root = a.mostSpecificLibraryRoot(k)
		j.trust = a.libraryScan.snapshot.Roots[j.root]
		if j.trust == (libraryRootRecord{}) && a.libraryScan.previewing {
			j.trust = a.libraryScan.previewRoots[j.root]
		}
	}
	return j
}
func (j thumbnailJob) rootMatches() bool {
	if j.root == "" || j.trust == (libraryRootRecord{}) {
		return true
	}
	now, err := currentLibraryRoot(j.root)
	return err == nil && j.trust.matches(now)
}

type thumbnailTask struct {
	job    thumbnailJob
	ctx    context.Context
	cancel context.CancelFunc
}
type thumbnailWorker struct {
	// Main-thread only fields.
	a        *app
	pending  map[thumbnailJobID]*thumbnailTask
	tasks    chan *thumbnailTask
	ctx      context.Context
	cancel   context.CancelFunc
	dispatch func(func())
	load     func(thumbnailJob) (ui.ImageSource, int64)
	closed   bool
}

func newThumbnailWorker(a *app, dispatch func(func()), load func(thumbnailJob) (ui.ImageSource, int64)) *thumbnailWorker {
	if dispatch == nil {
		dispatch = mygo.RunOnMain
	}
	if load == nil {
		load = loadThumbnail
	}
	ctx, cancel := context.WithCancel(context.Background())
	w := &thumbnailWorker{a: a, pending: map[thumbnailJobID]*thumbnailTask{}, tasks: make(chan *thumbnailTask, thumbnailPendingMax), ctx: ctx, cancel: cancel, dispatch: dispatch, load: load}
	for i := 0; i < thumbnailWorkers; i++ {
		go w.run()
	}
	return w
}
func (w *thumbnailWorker) request(j thumbnailJob) bool {
	if w.closed || len(w.pending) >= thumbnailPendingMax {
		return false
	}
	if old := w.pending[j.thumbnailJobID]; old != nil {
		if old.job != j {
			old.cancel()
		}
		return false
	}
	ctx, cancel := context.WithCancel(w.ctx)
	t := &thumbnailTask{j, ctx, cancel}
	w.pending[j.thumbnailJobID] = t
	w.tasks <- t // buffer >= max outstanding; never waits on a decoder
	return true
}
func (w *thumbnailWorker) cancelKey(key string) {
	for _, large := range []bool{false, true} {
		if t := w.pending[thumbnailJobID{key, large}]; t != nil {
			t.cancel()
		}
	}
}
func (w *thumbnailWorker) cancelPending() {
	for _, t := range w.pending {
		t.cancel()
	}
}
func (w *thumbnailWorker) close() {
	if w.closed {
		return
	}
	w.closed = true
	w.cancel()
	clear(w.pending)
}
func (w *thumbnailWorker) run() {
	for {
		select {
		case <-w.ctx.Done():
			return
		case t := <-w.tasks:
			if w.ctx.Err() != nil {
				return
			}
			var src ui.ImageSource
			var cost int64
			if t.ctx.Err() == nil {
				src, cost = w.load(t.job)
			}
			if w.ctx.Err() != nil {
				return
			}
			w.dispatch(func() { w.finish(t, src, cost) })
		}
	}
}
func (w *thumbnailWorker) finish(t *thumbnailTask, src ui.ImageSource, cost int64) {
	if w.closed || w.pending[t.job.thumbnailJobID] != t {
		return
	}
	delete(w.pending, t.job.thumbnailJobID)
	a, j := w.a, t.job
	if t.ctx.Err() == nil && !a.libraryScan.closed && a.thumbnailJob(j.key, a.items[j.key].Art, j.large) == j {
		a.thumbnails.tier(j.large).put(j.key, j.art, src, cost)
	}
	t.cancel()
	// A saturated queue only accepts another job when one retires. Make
	// sure its next paint occurs even for a rejected or failed task.
	if a.win != nil {
		a.win.Invalidate()
	}
}
