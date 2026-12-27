package main

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestStateWriterCoalescesImmutableSnapshots(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var callsMu sync.Mutex
	var calls []state
	w := newStateWriterWith(func(value state) stateWriteResult {
		callsMu.Lock()
		first := len(calls) == 0
		calls = append(calls, value)
		callsMu.Unlock()
		if first {
			close(started)
			<-release
		}
		return stateWriteResult{}
	})
	original := defaultState()
	original.Roots = []string{"root-old"}
	original.Files = []string{"file-old"}
	original.Saved = []string{"saved-old"}
	original.Recent = []string{"recent-old"}
	original.Names = []string{"playlist"}
	original.Lists["playlist"] = []string{"one", "two"}
	original.Pos["one"] = 12
	original.When["one"] = 100
	original.Watched["finished"] = true
	if seq := w.submit(original); seq != 1 {
		t.Fatal(seq)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("worker not started")
	}
	// Mutate every reference-bearing field while the worker owns its copy.
	original.Roots[0] = "root-new"
	original.Files[0] = "file-new"
	original.Saved[0] = "saved-new"
	original.Recent[0] = "recent-new"
	original.Names[0] = "renamed"
	original.Lists["playlist"][0] = "replaced"
	original.Pos["one"] = 999
	original.When["one"] = 222
	delete(original.Watched, "finished")
	original.Watched["new-finished"] = true
	var last uint64
	for i := 0; i < 200; i++ {
		original.Volume = float64(i) / 200
		last = w.submit(original)
	}
	// The intermediate snapshots must not accumulate while the first write
	// is blocked. Only the first and the very latest can run.
	close(release)
	result, finished := w.finish(2 * time.Second)
	if !finished || result.seq != last || result.err != nil {
		t.Fatal(result, finished)
	}
	callsMu.Lock()
	defer callsMu.Unlock()
	if len(calls) != 2 {
		t.Fatalf("expected coalesced two writes, got %d", len(calls))
	}
	first, final := calls[0], calls[1]
	if first.Roots[0] != "root-old" || first.Files[0] != "file-old" || first.Saved[0] != "saved-old" || first.Recent[0] != "recent-old" || first.Names[0] != "playlist" || !slices.Equal(first.Lists["playlist"], []string{"one", "two"}) || first.Pos["one"] != 12 || first.When["one"] != 100 || !first.Watched["finished"] || first.Watched["new-finished"] {
		t.Fatal("first snapshot mutated", first)
	}
	if final.Roots[0] != "root-new" || final.Lists["playlist"][0] != "replaced" || final.Pos["one"] != 999 || final.Volume != 199.0/200 || final.Watched["finished"] || !final.Watched["new-finished"] {
		t.Fatal("latest snapshot lost", final)
	}
	if w.submit(original) != 0 {
		t.Fatal("closed writer accepted a new request")
	}
}
func TestStateWriterBoundedFlushAndResult(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	w := newStateWriterWith(func(state) stateWriteResult {
		close(started)
		<-release
		return stateWriteResult{err: errors.New("simulated write failure")}
	})
	w.submit(defaultState())
	<-started
	start := time.Now()
	if _, finished := w.finish(50 * time.Millisecond); finished || time.Since(start) > 500*time.Millisecond {
		t.Fatal("shutdown did not honor deadline")
	}
	if seq := w.submit(defaultState()); seq != 0 {
		t.Fatal("closing writer accepted work")
	}
	close(release)
	r, ok := w.finish(time.Second)
	if !ok || r.seq != 1 || r.err == nil {
		t.Fatal(r, ok)
	}
}
func TestStateWriterRealDiskAndAppWarning(t *testing.T) {
	dir := t.TempDir()
	a := newApp(dir)
	a.Volume = .4
	a.save()
	a.stateWriter = newStateWriter(dir, a.persistentStore)
	a.notice = "Synthetic unrelated notice"
	a.Volume = .7
	a.save()
	// A concurrent save may become visible first; flush must persist the
	// latest snapshot regardless of intermediary completion.
	a.Names = []string{"Final"}
	a.Lists["Final"] = []string{"synthetic"}
	a.Pos["synthetic"] = 10
	a.Volume = .2
	a.save()
	a.Lists["Final"][0] = "last"
	a.Pos["synthetic"] = 12
	if !a.finishStateWrites() {
		t.Fatal(a.stateWarning)
	}
	b := newApp(dir)
	if b.Volume != .2 || b.Pos["synthetic"] != 12 || !slices.Equal(b.Lists["Final"], []string{"last"}) {
		t.Fatal("final persisted snapshot wrong", b.state)
	}
	if a.notice != "Synthetic unrelated notice" {
		t.Fatal("state save overwrote unrelated notice")
	}
}
