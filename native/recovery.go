package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
)

func playbackFailure(k string, err error) (string, bool) {
	if errors.Is(err, errAdvancedUnavailable) {
		return "Advanced playback is unavailable. Install libmpv2 or choose System in Settings.", false
	}
	if k == "" || streamRetryAddress(k) != "" {
		return "Stream unavailable. Check the address and connection.", false
	}
	info, statErr := os.Stat(k)
	if errors.Is(statErr, os.ErrNotExist) {
		return "File not found. Reconnect the folder or open the file again.", false
	}
	if errors.Is(statErr, os.ErrPermission) {
		return "Cannot read file: permission denied.", false
	}
	if statErr != nil || !info.Mode().IsRegular() {
		return "Cannot access a regular local video file.", false
	}
	message := ""
	if err != nil {
		message = strings.ToLower(err.Error())
	}
	switch {
	case strings.Contains(message, "permission denied") || strings.Contains(message, "access denied"):
		return "Cannot read file: permission denied.", false
	case strings.Contains(message, "no space") || strings.Contains(message, "disk full"):
		return "Storage is full. Free space before retrying.", false
	case strings.Contains(message, "audio device") || strings.Contains(message, "audio output") || strings.Contains(message, "display") || strings.Contains(message, "renderer"):
		return "Playback output failed. Check audio or display settings and reopen.", false
	case strings.Contains(message, "invalid data") || strings.Contains(message, "corrupt") || strings.Contains(message, "truncated file") || strings.Contains(message, "unrecognized file format"):
		return "The video appears damaged or incomplete. Replace it with a complete copy.", false
	case strings.Contains(message, "decoder") || strings.Contains(message, "codec") || strings.Contains(message, "unsupported") || strings.Contains(message, "format"):
		return "A decoder is missing or cannot play this video. Try a temporary compatibility copy.", true
	default:
		return "Playback failed. Try reopening or preparing a compatibility copy.", true
	}
}

// The address is retained for this single retry action in app memory,
// never written to history/settings, exposed to desktop controls or logged.
func streamRetryAddress(value string) string {
	u, err := url.Parse(value)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return ""
	}
	return value
}
func (a *app) retryCurrentStream() {
	if v := streamRetryAddress(a.retryStream); v != "" {
		a.play(v)
	}
}
func (a *app) failed(k string, e error) {
	a.clearQueue()
	a.retry, a.retryStream = "", ""
	if k == "" {
		a.retryStream = streamRetryAddress(a.activeStream)
	} else {
		a.retryStream = streamRetryAddress(k)
	}
	if a.retryStream != "" {
		a.notice, _ = playbackFailure(a.retryStream, e)
		return
	}
	var retry bool
	a.notice, retry = playbackFailure(k, e)
	if a.temp != "" {
		a.notice = "The temporary copy could not be played. Reopen the original video."
		return
	}
	if retry {
		a.retry = k
	}
}

type boundedFFmpegLog struct{ text []byte }

func (l *boundedFFmpegLog) Write(p []byte) (int, error) {
	n := len(p)
	const capBytes = 16 << 10
	if len(p) >= capBytes {
		l.text = append(l.text[:0], p[len(p)-capBytes:]...)
	} else {
		if past := len(l.text) + len(p) - capBytes; past > 0 {
			copy(l.text, l.text[past:])
			l.text = l.text[:len(l.text)-past]
		}
		l.text = append(l.text, p...)
	}
	return n, nil
}

type ffmpegProgress struct {
	partial  []byte
	dropping bool
	micros   atomic.Int64
}

func (p *ffmpegProgress) Write(b []byte) (int, error) {
	n := len(b)
	for _, c := range b {
		if c == '\n' {
			if !p.dropping {
				line := strings.TrimSpace(string(p.partial))
				if raw, ok := strings.CutPrefix(line, "out_time_us="); ok {
					if v, e := strconv.ParseInt(raw, 10, 64); e == nil && v >= 0 && v <= int64(7*24*time.Hour/time.Microsecond) && v > p.micros.Load() {
						p.micros.Store(v)
					}
				}
			}
			p.partial = p.partial[:0]
			p.dropping = false
		} else if len(p.partial) < 4096 && !p.dropping {
			p.partial = append(p.partial, c)
		} else {
			p.dropping = true
		}
	}
	return n, nil
}
func (p *ffmpegProgress) duration() time.Duration {
	return time.Duration(p.micros.Load()) * time.Microsecond
}
func (p *ffmpegProgress) label(prefix string, seconds float64) string {
	elapsed := p.duration()
	if elapsed <= 0 {
		return prefix + "…"
	}
	ts := fmt.Sprintf("%d:%02d", int(elapsed/time.Minute), int(elapsed/time.Second)%60)
	if seconds > 0 && !math.IsNaN(seconds) && !math.IsInf(seconds, 0) && seconds <= 7*24*3600 {
		percent := min(99, int(elapsed.Seconds()/seconds*100))
		return fmt.Sprintf("%s — %d%% (%s processed)", prefix, percent, ts)
	}
	return fmt.Sprintf("%s — %s processed", prefix, ts)
}

type conversionFailure struct{ message string }

func (e *conversionFailure) Error() string { return e.message }
func ffmpegFailure(ctx context.Context, err error, diagnostic string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil {
		return nil
	}
	s := strings.ToLower(diagnostic)
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return &conversionFailure{"FFmpeg is not installed. Install FFmpeg from your operating system’s packages and retry."}
	case strings.Contains(s, "no space left") || strings.Contains(s, "disk full"):
		return &conversionFailure{"Not enough free disk space for the temporary copy. Free space and retry."}
	case strings.Contains(s, "permission denied") || strings.Contains(s, "access denied"):
		return &conversionFailure{"Cannot read the source or write temporary storage. Check permissions."}
	case strings.Contains(s, "unknown encoder") || strings.Contains(s, "encoder not found") || strings.Contains(s, "decoder not found"):
		return &conversionFailure{"This FFmpeg installation lacks a required codec. Install a fuller FFmpeg build."}
	case strings.Contains(s, "invalid data") || strings.Contains(s, "corrupt") || strings.Contains(s, "could not find codec parameters"):
		return &conversionFailure{"The source may be incomplete or unsupported. Recheck the video file."}
	case strings.Contains(s, "matches no streams") || strings.Contains(s, "does not contain any stream"):
		return &conversionFailure{"No playable video or selected audio stream was found."}
	default:
		return &conversionFailure{"Could not prepare the temporary copy. Check the source file, FFmpeg codecs and available storage."}
	}
}

// The input is local media only. Do not accept concat, HLS, playlist
// demuxers, or external URLs as compatibility sources.
const localVideoFormats = "mov,matroska,webm,avi,mpegts,mpeg,ogg,asf,flv,mxf"

func compatible(ctx context.Context, k, path string) error {
	return compatibleProgress(ctx, k, path, &ffmpegProgress{})
}
func compatibleProgress(ctx context.Context, k, path string, progress *ffmpegProgress) error {
	source, err := captureMediaSource(k)
	if err != nil {
		return err
	}
	return compatibleSourceProgress(ctx, source, path, progress)
}
func compatibleSourceProgress(ctx context.Context, source mediaSourceIdentity, path string, progress *ffmpegProgress) error {
	if err := verifyMediaSources(source); err != nil {
		return err
	}
	path, err := conversionOutput(path, source)
	if err != nil {
		return err
	}
	args := []string{"-nostdin", "-loglevel", "error", "-nostats", "-progress", "pipe:1", "-stats_period", "0.25", "-y", "-protocol_whitelist", "file", "-format_whitelist", localVideoFormats, "-i", source.path,
		"-map", "0:V:0", "-map", "0:a:0?", "-vf", "scale=trunc(iw/2)*2:trunc(ih/2)*2,format=yuv420p", "-c:v", "libvpx", "-deadline", "realtime", "-cpu-used", "6", "-b:v", "3M", "-c:a", "libvorbis", "-ac", "2", "-f", "webm", path}
	if err := runMediaConversion(ctx, progress, args...); err != nil {
		return err
	}
	return verifyMediaSources(source)
}
func runMediaConversion(ctx context.Context, progress io.Writer, args ...string) error {
	tool, e := exec.LookPath("ffmpeg")
	if e != nil {
		return ffmpegFailure(ctx, e, "")
	}
	cmd := exec.CommandContext(ctx, tool, args...)
	cmd.Stdout = progress
	var log boundedFFmpegLog
	cmd.Stderr = &log
	// Bound waiting on pipes after cancellation if the subprocess fails to exit.
	cmd.WaitDelay = 2 * time.Second
	e = cmd.Run()
	return ffmpegFailure(ctx, e, string(log.text))
}

type compatibilityJob struct {
	*mediaConversionJob
	key string
}
type recoveryState struct {
	tempLease        *mediaTemp
	compatibilityJob *compatibilityJob
	originalMedia    *mediaSourceIdentity
}

func (a *app) convert() {
	k := a.retry
	if k == "" || a.compatibilityJob != nil || a.cancel != nil {
		return
	}
	if a.trackJob != nil {
		a.notice = "Wait for the previous audio preparation to finish."
		return
	}
	if _, e := exec.LookPath("ffmpeg"); e != nil {
		a.notice = ffmpegFailure(context.Background(), e, "").Error()
		return
	}
	source, e := captureMediaSource(k)
	if e != nil {
		a.notice = e.Error()
		a.retry = ""
		return
	}
	lease, e := createMediaTemp(a.dir, "video.webm")
	if e != nil {
		a.notice = "Cannot create private temporary video storage. Check permissions and free space."
		return
	}
	if !lease.validPath(false) {
		lease.release()
		a.notice = "Temporary video storage changed. Retry later."
		return
	}
	job := &compatibilityJob{key: k, mediaConversionJob: newMediaConversionJob(lease, a.items[k].Seconds, source)}
	a.compatibilityJob = job
	a.pending = lease.path
	a.cancel = job.cancel
	a.retry = ""
	a.notice = "Preparing a temporary copy…"
	job.start(func() error {
		return compatibleSourceProgress(job.ctx, source, lease.path, &job.progress)
	})
}

func (a *app) pollCompatibility(c *ui.Context) {
	job := a.compatibilityJob
	if job == nil {
		return
	}
	select {
	case <-job.done:
		a.compatibilityJob = nil
		a.pending = ""
		a.cancel = nil
		e := job.prepared()
		job.cancel()
		if e != nil {
			job.release()
			if errors.Is(e, context.Canceled) {
				a.notice = "Compatibility copy canceled."
			} else {
				a.notice = e.Error()
			}
			if errors.Is(e, errMediaSourceChanged) {
				a.retry = ""
			} else {
				a.retry = job.key
			}
			return
		}
		retired := false
		if a.openVideoChecked(job.key, job.lease.path, job.verifyOutput, func(p playbackPlayer) {
			retired = true
			job.releaseAfterCandidate(p)
		}, false) {
			a.temp = job.lease.path
			a.tempLease = job.lease
		} else {
			if !retired {
				job.release()
			}
			a.retry = ""
			if a.notice == "" {
				a.notice = "The temporary compatibility copy could not be played. Reopen the original video."
			}
		}
	default:
		if job.ctx.Err() != nil {
			a.notice = "Canceling conversion…"
		} else {
			a.notice = job.progress.label("Preparing a temporary copy", job.seconds)
		}
		if c != nil {
			c.After(100 * time.Millisecond)
		}
	}
}
func (a *app) shutdownCompatibility() {
	job := a.compatibilityJob
	if job == nil {
		return
	}
	job.shutdown()
	a.compatibilityJob = nil
	a.pending = ""
	a.cancel = nil
}
