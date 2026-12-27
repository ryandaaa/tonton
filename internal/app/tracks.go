package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"tonton/internal/fileguard"
	"tonton/internal/subtitle"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *app) chooseSubtitle() {
	paths, err := mygo.Dialog.Open(a.subtitleDialogOptions())
	if err != nil {
		a.notice = err.Error()
		return
	}
	if len(paths) == 0 {
		return
	}
	if err := a.loadSubtitle(paths[0]); err != nil {
		a.notice = err.Error()
	}
}

func (a *app) loadSubtitle(path string) error {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 8<<20 {
		return errors.New("Subtitle file is unavailable or too large.")
	}
	ext := strings.ToLower(filepath.Ext(path))
	if p := a.advanced(); p != nil {
		if ext != ".srt" && ext != ".vtt" && ext != ".ass" && ext != ".ssa" {
			return errors.New("Choose SRT, VTT, ASS or SSA subtitles.")
		}
		if !p.AddExternalSubtitle(path) {
			return errors.New("Subtitle could not be attached.")
		}
		a.cues = nil
		a.subtitleIndex = nil
		a.subtitlePath = path
		a.subtitleDelay = 0
		p.SubtitleDelay(0)
		a.notice = ""
		a.backendNotice = ""
		return nil
	}
	if ext != ".srt" && ext != ".vtt" {
		return errors.New("SRT and VTT work with the system engine. ASS/SSA require Advanced playback.")
	}
	f, err := os.Open(path)
	if err != nil {
		return errors.New("Cannot read subtitle file.")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (8<<20)+1))
	if err != nil || len(data) > 8<<20 {
		return errors.New("Cannot read subtitle file.")
	}
	cues, err := subtitle.Parse(subtitle.Decode(data))
	if err != nil {
		return err
	}
	a.cues, a.subtitlePath = cues, path
	a.subtitleIndex = subtitle.NewTimeline(cues)
	a.subtitleDelay = 0
	a.notice = ""
	return nil
}

// Only exact sidecar names are loaded automatically. An explicitly selected
// subtitle always replaces this choice.
func (a *app) loadSidecar(path string) {
	stem := strings.TrimSuffix(path, filepath.Ext(path))
	exts := []string{".srt", ".vtt"}
	if a.advanced() != nil {
		exts = []string{".ass", ".ssa", ".srt", ".vtt"}
	}
	root, trust := a.libraryRootTrust(path)
	if root != "" && !fileguard.TrustedDescendant(root, trust, path) {
		return
	}
	for _, ext := range exts {
		sidecar := stem + ext
		// Only regular exact-name companions are automatically opened;
		// an explicitly chosen subtitle is a separate user action.
		info, e := os.Lstat(sidecar)
		if e != nil || !info.Mode().IsRegular() {
			continue
		}
		if root != "" && !fileguard.TrustedDescendant(root, trust, sidecar) {
			continue
		}
		if a.loadSubtitle(sidecar) == nil {
			return
		}
	}
}

type audioPreparationJob struct {
	*mediaConversionJob
	id    uint64
	key   string
	audio string
}

func (a *app) trackJobCurrent(job *audioPreparationJob) bool {
	return job != nil && a.trackID == job.id && a.p != nil && a.now == job.key
}

// Playback replacement/exit invalidates the job without forgetting it
// until the worker stops writing. No second conversion may start while
// this one is still being cleaned up.
func (a *app) cancelTrack() {
	a.trackID++
	a.originalMedia = nil
	if a.trackJob != nil {
		a.trackJob.cancel()
	}
}

// Explicit user cancellation keeps the generation so the current player
// can show "canceled" after the actual worker settles.
func (a *app) requestTrackCancel() {
	if a.trackJob != nil {
		a.trackJob.cancel()
	}
}

func (a *app) shutdownTrack() {
	if job := a.trackJob; job != nil {
		job.shutdown()
		a.trackJob = nil
	}
}

// Copy the video stream and replace its audio in a temporary local container.
func muxAudio(ctx context.Context, videoPath, audioPath, out string) error {
	return muxAudioProgress(ctx, videoPath, audioPath, out, &ffmpegProgress{})
}
func muxAudioProgress(ctx context.Context, videoPath, audioPath, out string, progress *ffmpegProgress) error {
	video, err := captureMediaSource(videoPath)
	if err != nil {
		return err
	}
	audio, err := captureMediaSource(audioPath)
	if err != nil {
		return err
	}
	return muxAudioSourceProgress(ctx, video, audio, out, progress)
}
func muxAudioSourceProgress(ctx context.Context, video, audio mediaSourceIdentity, out string, progress *ffmpegProgress) error {
	if err := verifyMediaSources(video, audio); err != nil {
		return err
	}
	out, err := conversionOutput(out, video, audio)
	if err != nil {
		return err
	}
	if err := runMediaConversion(ctx, progress, "-nostdin", "-loglevel", "error", "-nostats", "-progress", "pipe:1", "-stats_period", "0.25", "-y",
		"-protocol_whitelist", "file", "-format_whitelist", localVideoFormats, "-i", video.path,
		"-protocol_whitelist", "file", "-format_whitelist", "wav,mp3,flac,aac,ogg,mov,matroska,webm,ac3,ape,aiff", "-i", audio.path,
		"-map", "0:V:0", "-map", "1:a:0", "-c:v", "copy", "-c:a", "aac", "-af", "apad", "-shortest", "-f", "matroska", out); err != nil {
		return err
	}
	return verifyMediaSources(video, audio)
}

func (a *app) switchAudio() {
	if a.p == nil || a.now == "" {
		a.notice = "Custom audio requires a local video."
		return
	}
	if a.trackJob != nil || a.compatibilityJob != nil {
		a.notice = "Wait for the previous media preparation to finish."
		return
	}
	paths, err := mygo.Dialog.Open(a.audioDialogOptions())
	if err != nil {
		a.notice = err.Error()
		return
	}
	if len(paths) == 0 {
		return
	}
	a.attachAudio(paths[0])
}

func (a *app) attachAudio(path string) {
	if a.p == nil || a.now == "" {
		a.notice = "Custom audio requires a local video."
		return
	}
	if a.trackJob != nil || a.compatibilityJob != nil {
		a.notice = "Wait for the previous media preparation to finish."
		return
	}
	audio, err := captureMediaSource(path)
	if err != nil {
		a.notice = "Audio file is unavailable."
		return
	}
	if p := a.advanced(); p != nil {
		if p.AddExternalAudio(audio.path) {
			a.notice = ""
			a.backendNotice = ""
			a.hud.text = "Adding audio…"
			a.hud.shown = time.Now()
		} else {
			a.notice = "Could not attach the selected audio."
		}
		return
	}
	video, err := captureMediaSource(a.now)
	if err == nil && a.originalMedia != nil && !sameMediaSource(*a.originalMedia, video) {
		err = &conversionFailure{"The original video changed. Reopen it before preparing custom audio."}
	}
	if err != nil {
		a.notice = err.Error()
		return
	}
	lease, err := createMediaTemp(a.dir, "audio.mkv")
	if err != nil {
		a.notice = "Cannot create temporary audio copy."
		return
	}
	if !lease.validPath(false) {
		lease.release()
		a.notice = "Temporary audio storage changed."
		return
	}
	seconds := a.p.Duration().Seconds()
	if seconds <= 0 {
		seconds = a.items[a.now].Seconds
	}
	job := &audioPreparationJob{
		id: a.trackID, key: a.now, audio: audio.path,
		mediaConversionJob: newMediaConversionJob(lease, seconds, video, audio),
	}
	a.trackJob = job
	a.notice = ""
	job.start(func() error {
		return muxAudioSourceProgress(job.ctx, video, audio, lease.path, &job.progress)
	})
}

func (a *app) pollTrack(c *ui.Context) {
	job := a.trackJob
	if job == nil {
		return
	}
	select {
	case <-job.done:
		a.trackJob = nil
		current := a.trackJobCurrent(job)
		e := job.prepared()
		job.cancel()
		if !current || e != nil {
			job.release()
			if current {
				if errors.Is(e, context.Canceled) {
					a.notice = "Audio preparation canceled."
				} else if e != nil {
					a.notice = e.Error()
				}
			}
			return
		}
		retired := false
		if !a.replaceTrackOwnedChecked(job.key, job.lease.path, job.audio, job.lease, job.verifyOutput, func(p playbackPlayer) {
			retired = true
			job.releaseAfterCandidate(p)
		}) {
			if !retired {
				job.release()
			}
			if a.notice == "" {
				a.notice = "The temporary audio copy could not be played. Original video retained."
			}
		}
	default:
		if c != nil {
			c.After(100 * time.Millisecond)
		}
	}
}

func (a *app) replaceTrack(key, path, audio string) {
	a.replaceTrackOwned(key, path, audio, nil)
}

func (a *app) replaceTrackOwned(key, path, audio string, lease *mediaTemp) bool {
	return a.replaceTrackOwnedChecked(key, path, audio, lease, nil, nil)
}
func (a *app) replaceTrackOwnedChecked(key, path, audio string, lease *mediaTemp, verify func() error, reject func(playbackPlayer)) bool {
	if a.p == nil || a.now != key || (lease != nil && !lease.validOutput()) {
		return false
	}
	// Restore the exact original video, not a new file at the same
	// pathname. The same check is repeated immediately before adoption.
	source := a.originalMedia
	check := func() error {
		if source != nil {
			if err := verifyMediaSources(*source); err != nil {
				return err
			}
		}
		if verify != nil {
			return verify()
		}
		return nil
	}
	if err := check(); err != nil {
		a.notice = err.Error()
		return false
	}
	pos, playing := a.p.Position().Seconds(), a.p.Playing()
	cues, sub, delay := a.cues, a.subtitlePath, a.subtitleDelay
	index := a.subtitleIndex
	if !a.openVideoChecked(key, path, check, reject, !playing) {
		return false
	}
	a.Pos[key] = pos
	a.cues, a.subtitlePath, a.audioPath = cues, sub, audio
	a.subtitleIndex = index
	a.subtitleDelay = delay
	a.pausedOnLoad = !playing
	if lease != nil {
		a.temp = path
		a.tempLease = lease
	}
	a.notice = ""
	return true
}

func (a *app) originalAudio() {
	if p := a.advanced(); p != nil && a.temp == "" {
		if !p.OriginalAudio() {
			a.notice = "Original audio unavailable."
		}
		return
	}
	if a.p != nil && a.now != "" && a.audioPath != "" {
		a.replaceTrack(a.now, a.now, "")
	}
}

func (a *app) setFullscreen(full bool) {
	if a.win == nil || a.full == full {
		return
	}
	a.full = full
	a.win.SetFullScreen(full)
	a.desktopMediaChanged()
}

func (a *app) playerNotice() string {
	if job := a.trackJob; a.trackJobCurrent(job) {
		if job.ctx.Err() != nil {
			return "Canceling audio preparation…"
		}
		return job.progress.label("Preparing custom audio", job.seconds)
	}
	return a.notice
}
