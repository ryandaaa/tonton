package main

import (
	"context"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/egoist/mygo"
)

// Watching is best effort. Manual refresh remains available when a source is
// on a filesystem without native notifications.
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
	roots := slices.Clone(a.Roots)
	for _, root := range roots {
		go func(path string) {
			watcher, err := mygo.WatchFiles(ctx, path, mygo.FileWatchOptions{Recursive: true, HintsOnly: true, Debounce: time.Second, MaxDelay: 3 * time.Second})
			if err != nil {
				if ctx.Err() == nil {
					fmt.Fprintln(os.Stderr, "tonton: watch:", path, err)
				}
				return
			}
			defer watcher.Close()
			for {
				_, err = watcher.Next(ctx)
				if err != nil {
					return
				}
				mygo.RunOnMain(func() {
					if ctx.Err() != nil {
						return
					}
					if a.p != nil {
						a.watchPending = true
						return
					}
					a.refresh()
				})
			}
		}(root)
	}
}
