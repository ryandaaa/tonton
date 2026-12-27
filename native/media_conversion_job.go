package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// File identity is captured from an opened handle, not a lazy pathname
// FileInfo (on Windows, a pathname's file ID may be fetched much later).
// Compare identity, size and modification time; this detects ordinary
// replacement/mutation, not a deliberate in-place same-size+mtime rewrite.
type mediaSourceIdentity struct {
	path string
	info os.FileInfo
}

func captureMediaSource(path string) (mediaSourceIdentity, error) {
	var source mediaSourceIdentity
	if path == "" {
		return source, &conversionFailure{"The original local file is unavailable."}
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return source, err
	}
	// An ordinary directory/device/etc. is rejected before opening. Verify
	// the actual opened file again to avoid trusting a preflight stat.
	if st, e := os.Stat(abs); e != nil || !st.Mode().IsRegular() {
		return source, &conversionFailure{"The original local file is unavailable."}
	}
	f, err := openMediaSourceFile(abs)
	if err != nil {
		return source, &conversionFailure{"The original local file is unavailable."}
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return source, &conversionFailure{"The original local file is unavailable."}
	}
	return mediaSourceIdentity{path: abs, info: st}, nil
}

func sameMediaSource(a, b mediaSourceIdentity) bool {
	return a.path == b.path && a.info != nil && b.info != nil &&
		os.SameFile(a.info, b.info) && a.info.Size() == b.info.Size() &&
		a.info.ModTime().Equal(b.info.ModTime())
}

var errMediaSourceChanged = &conversionFailure{"The video or selected audio changed during preparation. Reopen the original and retry."}

func verifyMediaSources(sources ...mediaSourceIdentity) error {
	for _, source := range sources {
		fresh, err := captureMediaSource(source.path)
		if err != nil || !sameMediaSource(source, fresh) {
			return errMediaSourceChanged
		}
	}
	return nil
}

// Defensive helper for explicit conversion callers too: FFmpeg's -y
// must never truncate one of the source files, including a hardlink alias.
func conversionOutput(out string, sources ...mediaSourceIdentity) (string, error) {
	abs, err := filepath.Abs(out)
	if err != nil {
		return "", err
	}
	if out == "" {
		return "", errors.New("Missing conversion output path.")
	}
	existing, err := os.Lstat(abs)
	var output mediaSourceIdentity
	if err == nil {
		if !existing.Mode().IsRegular() {
			return "", &conversionFailure{"The temporary output is not a regular file."}
		}
		output, err = captureMediaSource(abs)
		if err != nil {
			return "", err
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	for _, s := range sources {
		if s.path == abs || (output.info != nil && os.SameFile(s.info, output.info)) {
			return "", &conversionFailure{"The output must not replace an original video or audio file."}
		}
	}
	return abs, nil
}

// One worker owns preparation. App fields are accessed only by UI poll or
// shutdown, never a callback from the conversion goroutine. The close of
// done publishes err and the final output to its sole main-thread adopter.
type mediaConversionJob struct {
	lease    *mediaTemp
	sources  []mediaSourceIdentity
	output   mediaSourceIdentity
	progress ffmpegProgress
	seconds  float64
	cancel   context.CancelFunc
	ctx      context.Context
	done     chan struct{}
	err      error

	abandoned atomic.Bool
	dispose   sync.Once
}

func newMediaConversionJob(lease *mediaTemp, seconds float64, sources ...mediaSourceIdentity) *mediaConversionJob {
	ctx, cancel := context.WithCancel(context.Background())
	return &mediaConversionJob{
		lease: lease, sources: append([]mediaSourceIdentity(nil), sources...),
		seconds: seconds, ctx: ctx, cancel: cancel, done: make(chan struct{}),
	}
}

// If shutdown abandons work after a bounded wait, only the worker may
// touch the still-running output. sync.Once prevents duplicate cleanup
// when cancellation and completion race. No caller releases a lease
// while FFmpeg is still writing it.
func (j *mediaConversionJob) release() {
	j.dispose.Do(func() { j.lease.release() })
}

// A candidate may have started a native asynchronous decoder before the
// final source check rejected it. Do not unlink its input until that
// decoder really closed, even if its Close call already returned.
func (j *mediaConversionJob) releaseAfterCandidate(p playbackPlayer) {
	if closing, ok := p.(interface{ ClosedDone() <-chan struct{} }); ok {
		done := closing.ClosedDone()
		select {
		case <-done:
		default:
			go func() { <-done; j.release() }()
			return
		}
	}
	j.release()
}

func (j *mediaConversionJob) start(convert func() error) {
	go func() {
		defer func() {
			close(j.done)
			// If shutdown timed out just as we completed, either its
			// done branch or this abandon check owns cleanup (once).
			if j.abandoned.Load() {
				j.release()
			}
		}()
		if j.err = j.ctx.Err(); j.err == nil {
			j.err = verifyMediaSources(j.sources...)
		}
		if j.err == nil && !j.lease.validPath(false) {
			j.err = &conversionFailure{"Temporary media storage changed. Retry later."}
		}
		if j.err == nil {
			j.err = convert()
		}
		if j.err == nil {
			j.err = j.recordOutput()
		}
		if j.err != nil || j.ctx.Err() != nil || j.abandoned.Load() {
			j.release()
		}
	}()
}

func (j *mediaConversionJob) checkSourcesAndLease() error {
	if err := verifyMediaSources(j.sources...); err != nil {
		return err
	}
	if !j.lease.validOutput() {
		return &conversionFailure{"Temporary media changed or is incomplete. Reopen the original."}
	}
	return nil
}

func (j *mediaConversionJob) recordOutput() error {
	if err := j.checkSourcesAndLease(); err != nil {
		return err
	}
	output, err := captureMediaSource(j.lease.path)
	if err != nil || !os.SameFile(output.info, j.lease.info) || output.info.Size() <= 0 {
		return &conversionFailure{"Temporary media changed or is incomplete. Reopen the original."}
	}
	j.output = output
	return nil
}

func (j *mediaConversionJob) verifyOutput() error {
	if err := j.checkSourcesAndLease(); err != nil {
		return err
	}
	// The exact completed output must remain unchanged too, not merely
	// any nonempty data in the same app-owned inode.
	fresh, err := captureMediaSource(j.output.path)
	if err != nil || !sameMediaSource(j.output, fresh) {
		return &conversionFailure{"The prepared temporary media changed. Reopen the original."}
	}
	return nil
}

// Must be called only after done was observed. Check cancellation again
// before beginning player adoption; the separate verifyOutput callback
// is also called immediately before the old player is replaced.
func (j *mediaConversionJob) prepared() error {
	if err := j.ctx.Err(); err != nil {
		return err
	}
	if j.err != nil {
		return j.err
	}
	return j.verifyOutput()
}

func (j *mediaConversionJob) shutdown() {
	j.abandoned.Store(true)
	j.cancel()
	select {
	case <-j.done:
		j.release()
	case <-time.After(3 * time.Second):
		// Keep the lease exclusively worker-owned until its subprocess
		// stops. If the process itself dies, the conservative stale-job
		// sweep can recover the original owned output later.
		// The worker tests abandoned after conversion completes.
	}
}
