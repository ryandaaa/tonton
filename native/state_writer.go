package main

import (
	"errors"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// All reference-bearing fields of state are copied on the owning UI thread.
// New persistent reference fields must be added here if schema evolves.
func cloneState(v state) state {
	v.Roots = slices.Clone(v.Roots)
	v.Files = slices.Clone(v.Files)
	v.Saved = slices.Clone(v.Saved)
	v.Recent = slices.Clone(v.Recent)
	v.Names = slices.Clone(v.Names)
	v.Lists = maps.Clone(v.Lists)
	for key, list := range v.Lists {
		v.Lists[key] = slices.Clone(list)
	}
	v.Pos = maps.Clone(v.Pos)
	v.When = maps.Clone(v.When)
	v.Watched = maps.Clone(v.Watched)
	return v
}

type stateWriteRequest struct {
	seq   uint64
	value state
}
type stateWriteResult struct {
	seq        uint64
	warning    string
	err        error
	store      stateStore
	storeKnown bool
}

// Single worker owns the stateStore and immutable requests. Intermediate
// unstarted requests are replaced by the latest snapshot, never queued
// without bound. The UI does not wait for disk.
type stateWriter struct {
	mu               sync.Mutex
	wake             chan struct{}
	done             chan struct{}
	pending          *stateWriteRequest
	result           stateWriteResult
	latest           uint64
	writing, closing bool
	write            func(state) stateWriteResult
}

func newStateWriter(dir string, store stateStore) *stateWriter {
	return newStateWriterWith(func(value state) stateWriteResult {
		err := store.save(dir, value)
		return stateWriteResult{warning: store.warning, err: err, store: store, storeKnown: true}
	})
}
func newStateWriterWith(write func(state) stateWriteResult) *stateWriter {
	w := &stateWriter{wake: make(chan struct{}, 1), done: make(chan struct{}), write: write}
	go w.run()
	return w
}
func (w *stateWriter) signal() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}
func (w *stateWriter) submit(value state) uint64 {
	snapshot := cloneState(value)
	w.mu.Lock()
	if w.closing {
		w.mu.Unlock()
		return 0
	}
	w.latest++
	seq := w.latest
	w.pending = &stateWriteRequest{seq: seq, value: snapshot}
	w.mu.Unlock()
	w.signal()
	return seq
}
func (w *stateWriter) run() {
	defer close(w.done)
	for {
		w.mu.Lock()
		req := w.pending
		w.pending = nil
		if req == nil {
			closing := w.closing
			w.mu.Unlock()
			if closing {
				return
			}
			<-w.wake
			continue
		}
		w.writing = true
		w.mu.Unlock()
		result := w.write(req.value)
		result.seq = req.seq
		w.mu.Lock()
		w.result = result
		w.writing = false
		w.mu.Unlock()
	}
}
func (w *stateWriter) poll(after uint64) (stateWriteResult, bool, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.result, w.result.seq > after, w.writing || w.pending != nil
}
func (w *stateWriter) finish(timeout time.Duration) (stateWriteResult, bool) {
	w.mu.Lock()
	w.closing = true
	w.mu.Unlock()
	w.signal()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-w.done:
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.result, true
	case <-timer.C:
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.result, false
	}
}

type appStatePersistence struct {
	persistentStore                     stateStore
	stateWriter                         *stateWriter
	stateWriteApplied                   uint64
	stateWarning                        string // independent of playback / index / scanning notices
	stateWriteFailed, stateShuttingDown bool
}

func (a *app) loadPersistentState() {
	a.state, a.persistentStore = loadStateStore(a.dir)
	a.stateWarning = a.persistentStore.warning
}

// The separate library-index worker may preserve its derived cache rather
// than replacing it with an empty index after an unrecoverable state load.
func (a *app) stateHasUsableConfig() bool {
	s := &a.persistentStore
	return !s.blocked || s.primary.kind == "valid" || s.previous.kind == "valid"
}
func (a *app) applyStateResult(r stateWriteResult) {
	if r.seq != 0 && r.seq <= a.stateWriteApplied {
		return
	}
	a.stateWriteApplied = max(a.stateWriteApplied, r.seq)
	if r.storeKnown {
		a.persistentStore = r.store
	}
	a.stateWriteFailed = r.err != nil
	if r.err != nil {
		a.stateWarning = r.err.Error()
	} else {
		a.stateWarning = r.warning
	}
}
func (a *app) save() {
	if a.dir == "" {
		return
	}
	if a.stateWriter == nil && a.persistentStore.blocked {
		a.applyStateResult(stateWriteResult{err: errors.New(a.persistentStore.warning)})
		return
	}
	// Headless app tests intentionally save synchronously so existing
	// read-after-save tests and explicit data validation remain deterministic.
	if a.win != nil || a.stateWriter != nil {
		if a.stateWriter == nil {
			a.stateWriter = newStateWriter(a.dir, a.persistentStore)
		}
		if a.stateWriter.submit(a.state) == 0 {
			a.stateWarning = "Library settings writer is closed. Restart Tonton."
			a.stateWriteFailed = true
		}
		if a.win != nil && !a.stateShuttingDown {
			a.win.Invalidate()
		}
		return
	}
	err := a.persistentStore.save(a.dir, a.state)
	a.applyStateResult(stateWriteResult{warning: a.persistentStore.warning, err: err})
}
func (a *app) pollStateWrites(c *ui.Context) {
	if a.stateWriter == nil {
		return
	}
	result, newer, busy := a.stateWriter.poll(a.stateWriteApplied)
	if newer {
		a.applyStateResult(result)
	}
	if busy && c != nil {
		c.After(100 * time.Millisecond)
	}
}

// The application submits its final state after player shutdown, then
// drains the writer up to a fixed deadline. If storage is stalled, the
// app can exit; any interrupted staging files are not mistaken for state.
func (a *app) finishStateWrites() bool {
	a.stateShuttingDown = true
	a.save()
	if a.stateWriter == nil {
		return !a.stateWriteFailed
	}
	result, finished := a.stateWriter.finish(3 * time.Second)
	if result.seq != 0 {
		a.applyStateResult(result)
	}
	if !finished {
		a.stateWarning = "Library settings did not finish saving before shutdown. The last verified copy is retained."
		a.stateWriteFailed = true
		return false
	}
	a.stateWriter = nil
	return result.err == nil
}
