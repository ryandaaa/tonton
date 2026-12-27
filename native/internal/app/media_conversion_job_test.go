package app

import (
	"context"
	"errors"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"tonton/internal/subtitle"

	"github.com/egoist/mygo/ui"
)

func conversionFixture(t *testing.T, seconds string) (video, audio string) {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("FFmpeg not installed")
	}
	d := t.TempDir()
	video, audio = filepath.Join(d, "video.mp4"), filepath.Join(d, "selected.wav")
	run := func(args ...string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		if b, e := exec.CommandContext(ctx, ffmpeg, append([]string{"-nostdin", "-loglevel", "error"}, args...)...).CombinedOutput(); e != nil {
			t.Fatal(e, string(b))
		}
	}
	// All content is synthetic. The audio is silence, no music source.
	run("-f", "lavfi", "-i", "testsrc2=size=160x90:rate=12", "-t", seconds, "-c:v", "libx264", "-preset", "ultrafast", "-threads", "2", video)
	run("-f", "lavfi", "-i", "anullsrc=r=48000:cl=mono", "-t", seconds, "-c:a", "pcm_s16le", audio)
	return
}

// Replace an inode while keeping the original bytes, size and mtime. A
// path/content/size-only comparison would accept this replacement.
func replaceMediaIdentity(t *testing.T, path string) string {
	t.Helper()
	info, e := os.Stat(path)
	if e != nil {
		t.Fatal(e)
	}
	data, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	old := path + ".previous"
	if e = os.Rename(path, old); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(path, data, 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Chtimes(path, info.ModTime(), info.ModTime()); e != nil {
		t.Fatal(e)
	}
	return old
}

func waitConversion(t *testing.T, job *mediaConversionJob) {
	t.Helper()
	select {
	case <-job.done:
	case <-time.After(30 * time.Second):
		t.Fatal("conversion did not finish")
	}
}

func TestConversionSourceIdentityReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "video.mkv")
	if e := os.WriteFile(path, []byte("synthetic"), 0600); e != nil {
		t.Fatal(e)
	}
	source, e := captureMediaSource(path)
	if e != nil || verifyMediaSources(source) != nil {
		t.Fatal("original identity", e)
	}
	old := replaceMediaIdentity(t, path)
	fresh, e := captureMediaSource(path)
	if e != nil || fresh.info.Size() != source.info.Size() || !fresh.info.ModTime().Equal(source.info.ModTime()) {
		t.Fatal("fixture did not preserve size and time", e)
	}
	if sameMediaSource(source, fresh) || !errors.Is(verifyMediaSources(source), errMediaSourceChanged) {
		t.Fatal("same size/time replacement accepted")
	}
	if e := os.Remove(path); e != nil {
		t.Fatal(e)
	}
	if e := os.Rename(old, path); e != nil {
		t.Fatal(e)
	}
	if e := verifyMediaSources(source); e != nil {
		t.Fatal("original inode not recognized", e)
	}
	if e := os.WriteFile(path, []byte("changed-size"), 0600); e != nil {
		t.Fatal(e)
	}
	if !errors.Is(verifyMediaSources(source), errMediaSourceChanged) {
		t.Fatal("in-place mutation accepted")
	}
}

func TestMediaConversionRejectsOriginalAliases(t *testing.T) {
	video, audio := conversionFixture(t, "2")
	for _, p := range []string{video, audio} {
		alias := p + ".link"
		if e := os.Link(p, alias); e != nil {
			t.Skip("hardlinks unsupported", e)
		}
		before, e := os.Stat(p)
		if e != nil {
			t.Fatal(e)
		}
		if err := muxAudio(t.Context(), video, audio, alias); err == nil {
			t.Fatal("mux accepted source alias")
		}
		after, e := os.Stat(p)
		if e != nil || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
			t.Fatal("original source changed", e)
		}
	}
	if err := compatible(t.Context(), video, video); err == nil {
		t.Fatal("compatibility accepted source as output")
	}
}

func TestCompatibilityRejectsReplacementBeforeAdopt(t *testing.T) {
	video, _ := conversionFixture(t, "3")
	a := newApp(t.TempDir())
	a.retry = video
	a.items[video] = film{Name: "Synthetic", Seconds: 3}
	a.convert()
	job := a.compatibilityJob
	if job == nil {
		t.Fatal("conversion missing", a.notice)
	}
	t.Cleanup(a.shutdownCompatibility)
	waitConversion(t, job.mediaConversionJob)
	if job.err != nil || !job.lease.validOutput() || job.progress.duration() <= 0 {
		t.Fatal("real conversion failed", job.err, job.progress.duration())
	}
	replaceMediaIdentity(t, video)
	a.pollCompatibility(nil)
	if a.p != nil || a.compatibilityJob != nil || a.retry != "" || !strings.Contains(a.notice, "changed") {
		t.Fatal("stale compatibility output adopted", a.notice)
	}
	if _, e := os.Stat(job.lease.path); !os.IsNotExist(e) {
		t.Fatal("stale compatibility output survived", e)
	}
}

func TestAudioPreparationRejectsReplacementBeforeAdopt(t *testing.T) {
	for _, change := range []string{"video", "audio"} {
		t.Run(change, func(t *testing.T) {
			video, audio := conversionFixture(t, "3")
			a := newApp(t.TempDir())
			old := &transactionFixturePlayer{}
			a.p, a.now, a.loaded = old, video, true
			a.items[video] = film{Name: "Synthetic", Seconds: 3}
			a.attachAudio(audio)
			job := a.trackJob
			if job == nil {
				t.Fatal("audio preparation missing", a.notice)
			}
			t.Cleanup(func() { a.shutdownTrack(); a.stop() })
			waitConversion(t, job.mediaConversionJob)
			if job.err != nil || !job.lease.validOutput() || job.progress.duration() <= 0 {
				t.Fatal("real mux failed", job.err, job.progress.duration())
			}
			if change == "video" {
				replaceMediaIdentity(t, video)
			} else {
				replaceMediaIdentity(t, audio)
			}
			a.pollTrack(nil)
			if a.p != old || old.closed || a.trackJob != nil || a.audioPath != "" || !strings.Contains(a.notice, "changed") {
				t.Fatal("stale audio output adopted or original player altered", a.notice)
			}
			if _, e := os.Stat(job.lease.path); !os.IsNotExist(e) {
				t.Fatal("stale audio output survived", e)
			}
		})
	}
}

// Use the real local FFmpeg, throttle its first input to give deterministic
// time for the UI to observe genuine progress, cancellation and replacement.
func throttleFFmpeg(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Unix fixture wrapper")
	}
	ffmpeg, e := exec.LookPath("ffmpeg")
	if e != nil {
		t.Skip("FFmpeg not installed")
	}
	d := t.TempDir()
	script := "#!/bin/sh\nexec '" + strings.ReplaceAll(ffmpeg, "'", "'\"'\"'") + "' -readrate 3 \"$@\"\n"
	if e := os.WriteFile(filepath.Join(d, "ffmpeg"), []byte(script), 0700); e != nil {
		t.Fatal(e)
	}
	t.Setenv("PATH", d+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func waitActualProgress(t *testing.T, job *mediaConversionJob) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if job.progress.duration() > 0 {
			return
		}
		select {
		case <-job.done:
			t.Fatal("job ended before actual progress", job.err)
		default:
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("actual FFmpeg progress not observed")
}

func TestAudioPreparationDetectsSourceChangeDuringFFmpeg(t *testing.T) {
	video, audio := conversionFixture(t, "6")
	throttleFFmpeg(t)
	a := newApp(t.TempDir())
	old := &transactionFixturePlayer{}
	a.p, a.now = old, video
	a.attachAudio(audio)
	job := a.trackJob
	if job == nil {
		t.Fatal(a.notice)
	}
	t.Cleanup(func() { a.shutdownTrack(); a.stop() })
	waitActualProgress(t, job.mediaConversionJob)
	replaceMediaIdentity(t, audio)
	waitConversion(t, job.mediaConversionJob)
	if !errors.Is(job.err, errMediaSourceChanged) {
		t.Fatal("post-FFmpeg check did not reject changed audio", job.err)
	}
	a.pollTrack(nil)
	if a.p != old || old.closed || a.trackJob != nil || !strings.Contains(a.notice, "changed") {
		t.Fatal("changed audio selected", a.notice)
	}
	if _, e := os.Stat(job.lease.path); !os.IsNotExist(e) {
		t.Fatal("stale output survived", e)
	}
}

func TestAudioPreparationNativeProgressSingleJobCancel(t *testing.T) {
	video, audio := conversionFixture(t, "12")
	throttleFFmpeg(t)
	a := newApp(t.TempDir())
	t.Setenv("TONTON_BACKEND", "System")
	a.items[video] = film{Name: "Synthetic", Seconds: 12}
	a.play(video)
	if a.p == nil {
		t.Fatal(a.notice)
	}
	t.Cleanup(func() { a.shutdownTrack(); a.stop() })
	a.p.Pause()
	tt := ui.NewTester(a.view, 1000, 650)
	waitPreparedPlayer(t, a, tt)
	old := a.p
	a.attachAudio(audio)
	job := a.trackJob
	if job == nil {
		t.Fatal(a.notice)
	}
	waitActualProgress(t, job.mediaConversionJob)
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if !strings.Contains(a.playerNotice(), "processed") {
		t.Fatal("real progress missing", a.playerNotice())
	}
	// A competing attachment and compatibility request must not start
	// or cancel another worker. One private lease remains outstanding.
	a.attachAudio(audio)
	a.retry = video
	a.convert()
	if a.trackJob != job || job.ctx.Err() != nil || a.compatibilityJob != nil {
		t.Fatal("competing jobs were accepted")
	}
	// Exercise the actual native player context menu cancellation.
	a.opened = false
	tt.RightClickAt(500, 200)
	if a.menu != "Audio & subtitles" || !a.opened {
		t.Fatal("audio menu unavailable")
	}
	if path := os.Getenv("TONTON_RECOVERY_SCREEN"); path != "" {
		f, e := os.Create(path)
		if e != nil {
			t.Fatal(e)
		}
		e = png.Encode(f, tt.Image())
		f.Close()
		if e != nil {
			t.Fatal(e)
		}
	}
	if b, ok := tt.Find("Cancel audio preparation"); ok {
		tt.ClickAt(b.X+b.W/2, b.Y+b.H/2)
	} else {
		t.Fatal("cancel action missing")
	}
	if job.ctx.Err() == nil {
		t.Fatal("native cancel did not signal context")
	}
	// The click may itself advance the UI and settle a very fast
	// cancellation. If not settled yet, the next attachment must still
	// be blocked until main poll consumes completion.
	if a.trackJob != nil {
		a.attachAudio(audio)
		if a.trackJob != job {
			t.Fatal("job replaced before cleanup")
		}
	}
	waitConversion(t, job.mediaConversionJob)
	a.pollTrack(nil)
	if a.trackJob != nil || a.p != old || a.audioPath != "" || !strings.Contains(a.notice, "canceled") {
		t.Fatal("cancel did not settle without replacing player", a.notice)
	}
	if _, e := os.Stat(job.lease.path); !os.IsNotExist(e) {
		t.Fatal("canceled audio output survived", e)
	}
	for _, p := range []string{video, audio} {
		if _, e := os.Stat(p); e != nil {
			t.Fatal("original removed", e)
		}
	}
}

func waitPreparedPlayer(t *testing.T, a *app, tt *ui.Tester) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(20 * time.Millisecond)
		if a.p == nil {
			t.Fatal("player closed", a.notice)
		}
		if a.loaded && a.p.Ready() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("player never became ready", a.notice)
}

func TestAudioPreparationSuccessAndOriginalIdentity(t *testing.T) {
	if runtime.GOOS != "linux" && os.Getenv("MEDIA") == "" {
		t.Skip("set MEDIA=1 for native decoder integration")
	}
	video, audio := conversionFixture(t, "30")
	a := newApp(t.TempDir())
	t.Setenv("TONTON_BACKEND", "System")
	a.items[video] = film{Name: "Synthetic", Seconds: 30}
	a.play(video)
	if a.p == nil {
		t.Fatal(a.notice)
	}
	t.Cleanup(func() { a.shutdownTrack(); a.stop() })
	a.p.Pause()
	tt := ui.NewTester(a.view, 1000, 650)
	waitPreparedPlayer(t, a, tt)
	a.p.Seek(2 * time.Second)
	for until := time.Now().Add(2 * time.Second); a.p.Position() < 1500*time.Millisecond && time.Now().Before(until); {
		tt.Advance(20 * time.Millisecond)
		time.Sleep(20 * time.Millisecond)
	}
	a.subtitlePath = "selected.srt"
	a.cues = []subtitle.Cue{{Start: 0, End: 3 * time.Second, Text: "Synthetic marker"}}
	a.subtitleDelay = 500 * time.Millisecond
	old := a.p
	a.attachAudio(audio)
	job := a.trackJob
	if job == nil {
		t.Fatal(a.notice)
	}
	waitConversion(t, job.mediaConversionJob)
	if job.err != nil || job.progress.duration() <= 0 {
		t.Fatal(job.err, job.progress.duration())
	}
	a.pollTrack(nil)
	if a.p == old || a.trackJob != nil || a.audioPath != audio || a.tempLease != job.lease {
		t.Fatal("successful conversion not adopted", a.notice)
	}
	waitPreparedPlayer(t, a, tt)
	if a.p.Playing() || a.subtitlePath != "selected.srt" || a.subtitleDelay != 500*time.Millisecond {
		t.Fatal("paused/subtitle state not preserved")
	}
	for until := time.Now().Add(2 * time.Second); a.p.Position() < 1500*time.Millisecond && time.Now().Before(until); {
		tt.Advance(20 * time.Millisecond)
		time.Sleep(20 * time.Millisecond)
	}
	if a.p.Position() < 1500*time.Millisecond {
		t.Fatal("seek state not preserved", a.p.Position())
	}
	// A different inode at the original path must not replace the
	// current working temporary player during restore.
	active := a.p
	original := replaceMediaIdentity(t, video)
	a.originalAudio()
	if a.p != active || a.tempLease != job.lease || a.audioPath != audio || !strings.Contains(a.notice, "changed") {
		t.Fatal("changed original restored", a.notice)
	}
	if e := os.Remove(video); e != nil {
		t.Fatal(e)
	}
	if e := os.Rename(original, video); e != nil {
		t.Fatal(e)
	}
	a.originalAudio()
	waitPreparedPlayer(t, a, tt)
	if a.p == active || a.audioPath != "" || a.tempLease != nil {
		t.Fatal("verified original could not be restored", a.notice)
	}
	if _, e := os.Stat(job.lease.path); !os.IsNotExist(e) {
		t.Fatal("retired audio lease survived", e)
	}
}

func TestAudioPreparationShutdownRealConversion(t *testing.T) {
	video, audio := conversionFixture(t, "12")
	throttleFFmpeg(t)
	a := newApp(t.TempDir())
	old := &transactionFixturePlayer{}
	a.p, a.now = old, video
	a.attachAudio(audio)
	job := a.trackJob
	if job == nil {
		t.Fatal(a.notice)
	}
	t.Cleanup(func() { a.shutdownTrack(); a.stop() })
	waitActualProgress(t, job.mediaConversionJob)
	a.requestTrackCancel()
	a.shutdownTrack()
	waitConversion(t, job.mediaConversionJob)
	if a.trackJob != nil || a.p != old || old.closed {
		t.Fatal("shutdown adopted or altered current player")
	}
	if _, e := os.Stat(job.lease.path); !os.IsNotExist(e) {
		t.Fatal("shutdown left completed conversion output", e)
	}
}

func TestMediaConversionAbandonedWorkerOwnsCleanup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "source.mkv")
	if e := os.WriteFile(path, []byte("source"), 0600); e != nil {
		t.Fatal(e)
	}
	source, e := captureMediaSource(path)
	if e != nil {
		t.Fatal(e)
	}
	lease, e := createMediaTemp(dir, "video.webm")
	if e != nil {
		t.Fatal(e)
	}
	job := newMediaConversionJob(lease, 1, source)
	started, unblock := make(chan struct{}), make(chan struct{})
	job.start(func() error {
		close(started)
		<-unblock // pathological subprocess/OS wait, even after cancel
		return os.WriteFile(lease.path, []byte("synthetic test"), 0600)
	})
	<-started
	begin := time.Now()
	job.shutdown()
	elapsed := time.Since(begin)
	if elapsed < 2900*time.Millisecond || elapsed > 5*time.Second {
		t.Fatal("unexpected shutdown bound", elapsed)
	}
	if _, e := os.Stat(lease.path); e != nil {
		t.Fatal("UI removed still-worker-owned output", e)
	}
	close(unblock)
	waitConversion(t, job)
	if _, e := os.Stat(lease.path); !os.IsNotExist(e) {
		t.Fatal("abandoned worker did not remove output", e)
	}
}

type asyncConversionCloseFixture struct {
	transactionFixturePlayer
	done chan struct{}
}

func (p *asyncConversionCloseFixture) ClosedDone() <-chan struct{} { return p.done }

func TestConversionRejectedCandidateLeaseWaitsNativeClose(t *testing.T) {
	d := t.TempDir()
	lease, e := createMediaTemp(d, "audio.mkv")
	if e != nil {
		t.Fatal(e)
	}
	job := newMediaConversionJob(lease, 1)
	t.Cleanup(job.cancel)
	candidate := &asyncConversionCloseFixture{done: make(chan struct{})}
	candidate.Close()
	job.releaseAfterCandidate(candidate)
	if _, e := os.Stat(lease.path); e != nil {
		t.Fatal("lease removed before actual close", e)
	}
	close(candidate.done)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, e := os.Stat(lease.path); os.IsNotExist(e) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("candidate close did not release lease")
}

func TestOpenVideoCheckedFinalGuardPreservesCurrentPlayer(t *testing.T) {
	video, _ := conversionFixture(t, "2")
	t.Setenv("TONTON_BACKEND", "System")
	a := newApp(t.TempDir())
	old := &transactionFixturePlayer{}
	a.p, a.now, a.loaded = old, "current", true
	a.queue = []string{"next"}
	source, e := captureMediaSource(video)
	if e != nil {
		t.Fatal(e)
	}
	rejected := false
	called := false
	if a.openVideoChecked(video, video, func() error {
		called = true
		// Candidate successfully opened, but the original pathname no
		// longer identifies the exact source used by the preparation.
		replaceMediaIdentity(t, video)
		return verifyMediaSources(source)
	}, func(p playbackPlayer) { rejected = true }, false) {
		t.Fatal("candidate accepted despite final source change")
	}
	if !called || !rejected || a.p != old || old.closed || a.now != "current" || len(a.queue) != 1 || !strings.Contains(a.notice, "changed") {
		t.Fatal("candidate rejection disturbed original playback", a.notice)
	}
	a.stop()
}

func TestAudioPreparationPlaybackSwitchDoesNotAdoptStaleCompletion(t *testing.T) {
	video, audio := conversionFixture(t, "12")
	throttleFFmpeg(t)
	a := newApp(t.TempDir())
	old := &transactionFixturePlayer{}
	a.p, a.now = old, video
	a.attachAudio(audio)
	job := a.trackJob
	if job == nil {
		t.Fatal(a.notice)
	}
	t.Cleanup(func() { a.shutdownTrack(); a.stop() })
	waitActualProgress(t, job.mediaConversionJob)
	a.stop()
	next := &transactionFixturePlayer{}
	a.p, a.now, a.notice = next, "different video", "New video notice"
	if a.trackJob != job || job.ctx.Err() == nil {
		t.Fatal("switch forgot outstanding worker")
	}
	waitConversion(t, job.mediaConversionJob)
	a.pollTrack(nil)
	if a.trackJob != nil || a.p != next || next.closed || !old.closed || a.notice != "New video notice" {
		t.Fatal("stale completion affected next video", a.notice)
	}
	if _, e := os.Stat(job.lease.path); !os.IsNotExist(e) {
		t.Fatal("switched audio output survived", e)
	}
}

func TestCompatibilityRejectsChangedCompletedOutput(t *testing.T) {
	video, _ := conversionFixture(t, "3")
	a := newApp(t.TempDir())
	a.retry = video
	a.convert()
	job := a.compatibilityJob
	if job == nil {
		t.Fatal(a.notice)
	}
	t.Cleanup(a.shutdownCompatibility)
	waitConversion(t, job.mediaConversionJob)
	if job.err != nil || !job.lease.validOutput() {
		t.Fatal("conversion failed", job.err)
	}
	// The same owned output inode may still be nonempty after accidental
	// modification. Its completed size/mtime is part of adoption identity.
	f, e := os.OpenFile(job.lease.path, os.O_WRONLY|os.O_APPEND, 0)
	if e != nil {
		t.Fatal(e)
	}
	_, e = f.WriteString("changed synthetic output")
	f.Close()
	if e != nil {
		t.Fatal(e)
	}
	if !job.lease.validOutput() {
		t.Fatal("fixture unexpectedly broke inode validation")
	}
	a.pollCompatibility(nil)
	if a.p != nil || a.compatibilityJob != nil || !strings.Contains(a.notice, "temporary media changed") {
		t.Fatal("changed complete output adopted", a.notice)
	}
	if _, e := os.Stat(job.lease.path); !os.IsNotExist(e) {
		t.Fatal("changed owned output survived", e)
	}
}
