package main

import (
	"context"
	"testing"
	"time"
)

func TestWatchHintDebounceAndFallback016(t *testing.T) {
	now := time.Now()
	if got := nextWatchDeadline(now, now.Add(2500*time.Millisecond), time.Second, 3*time.Second); !got.Equal(now.Add(3 * time.Second)) {
		t.Fatal("max deadline not bounded", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	hints := make(chan struct{}, 8)
	delivered := make(chan struct{}, 4)
	done := make(chan struct{})
	go func() {
		defer close(done)
		watchHintLoop(ctx, hints, 50*time.Millisecond, 200*time.Millisecond, time.Hour, func() { delivered <- struct{}{} })
	}()
	for range 6 {
		hints <- struct{}{}
		time.Sleep(5 * time.Millisecond)
	}
	select {
	case <-delivered:
	case <-time.After(time.Second):
		t.Fatal("no debounced delivery")
	}
	select {
	case <-delivered:
		t.Fatal("burst produced duplicate scan")
	case <-time.After(80 * time.Millisecond):
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("watch loop did not cancel")
	}
	select {
	case <-delivered:
		t.Fatal("delivery after cancellation")
	default:
	}

	pollCtx, pollCancel := context.WithCancel(context.Background())
	defer pollCancel()
	poll := make(chan struct{}, 1)
	go watchHintLoop(pollCtx, make(chan struct{}), time.Second, 3*time.Second, 25*time.Millisecond, func() {
		select {
		case poll <- struct{}{}:
		default:
		}
	})
	select {
	case <-poll:
	case <-time.After(time.Second):
		t.Fatal("no fallback poll")
	}
}
