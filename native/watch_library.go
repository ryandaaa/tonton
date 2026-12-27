package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
)

const (
	libraryWatchDebounce = 700 * time.Millisecond
	libraryWatchMaxDelay = 3 * time.Second
	libraryWatchPoll     = 45 * time.Second
	libraryWatchRetry    = 15 * time.Second
)

// All native sources share one bounded/coalescing hint queue and trailing
// debounce. Periodic signature-only fallback detects a reconnected drive,
// explicit-file changes, or a backend without native notifications. The UI
// still defers watch-triggered scans while playing a video.
func (a *app) watchLibrary() {
	if a.watchCancel != nil {
		a.watchCancel()
		a.watchCancel = nil
	}
	if a.win == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.watchCancel = cancel
	sources := newLibrarySources(a.Roots, a.Files)
	if len(sources.roots) == 0 && len(sources.files) == 0 {
		cancel()
		a.watchCancel = nil
		return
	}
	hints := make(chan struct{}, 1)
	notify := func() {
		select {
		case hints <- struct{}{}:
		default:
		}
	}
	watched := map[string]bool{}
	for _, root := range sources.roots {
		if len(watched) >= maxLibraryRoots {
			break
		}
		watched[pathMapKey(root)] = true
		go watchSource(ctx, root, true, notify)
	}
	// An explicit file's parent is enough to get rename/write hints.
	// Bound watcher count; remaining explicit sources use the poll.
	for _, file := range sources.files {
		parent := filepath.Dir(file)
		if len(watched) >= maxLibraryRoots {
			break
		}
		if watched[pathMapKey(parent)] {
			continue
		}
		watched[pathMapKey(parent)] = true
		go watchSource(ctx, parent, false, notify)
	}
	go watchHintLoop(ctx, hints, libraryWatchDebounce, libraryWatchMaxDelay, libraryWatchPoll, func() {
		mygo.RunOnMain(func() {
			if ctx.Err() != nil {
				return
			}
			if a.p != nil {
				a.watchPending = true
				return
			}
			a.refreshLibrary(false)
		})
	})
}
func watchSource(ctx context.Context, path string, recursive bool, notify func()) {
	var logged string
	for ctx.Err() == nil {
		w, e := mygo.WatchFiles(ctx, path, mygo.FileWatchOptions{Recursive: recursive, HintsOnly: true, Debounce: time.Second, MaxDelay: libraryWatchMaxDelay})
		if e == nil {
			if logged != "" {
				notify()
			}
			logged = ""
			for ctx.Err() == nil {
				_, e = w.Next(ctx)
				if e != nil {
					break
				}
				notify()
			}
			w.Close()
		}
		if ctx.Err() != nil {
			return
		}
		if e != nil && e.Error() != logged {
			logged = e.Error()
			fmt.Fprintln(os.Stderr, "tonton: watch:", path, e)
		}
		timer := time.NewTimer(libraryWatchRetry)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func nextWatchDeadline(first, now time.Time, debounce, maxDelay time.Duration) time.Time {
	deadline := now.Add(debounce)
	if max := first.Add(maxDelay); deadline.After(max) {
		return max
	}
	return deadline
}
func watchHintLoop(ctx context.Context, hints <-chan struct{}, debounce, maxDelay, poll time.Duration, deliver func()) {
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	var first time.Time
	var timer *time.Timer
	var fire <-chan time.Time
	stopTimer := func() {
		if timer != nil {
			timer.Stop()
		}
		fire = nil
		first = time.Time{}
	}
	defer stopTimer()
	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-hints:
			if !ok {
				hints = nil
				continue
			}
			now := time.Now()
			if first.IsZero() {
				first = now
			}
			wait := max(time.Duration(0), nextWatchDeadline(first, now, debounce, maxDelay).Sub(now))
			if timer == nil {
				timer = time.NewTimer(wait)
			} else {
				timer.Reset(wait)
			}
			fire = timer.C
		case <-fire:
			stopTimer()
			if ctx.Err() == nil {
				deliver()
			}
		case <-ticker.C:
			stopTimer()
			if ctx.Err() == nil {
				deliver()
			}
		}
	}
}
