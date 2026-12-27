package main

import (
	"context"
	"errors"
	"fmt"
	"golang.org/x/text/encoding/charmap"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/egoist/mygo"
)

type subtitleCue struct {
	start, end time.Duration
	text       string
}

var cueTime = regexp.MustCompile(`^(?:(\d{1,3}):)?([0-5]?\d):([0-5]\d)[,.](\d{3})$`)
var markup = regexp.MustCompile(`<[^>]*>|\{[^}]*\}`)

func parseCueTime(s string) (time.Duration, bool) {
	m := cueTime.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, false
	}
	n := func(i int) int { v, _ := strconv.Atoi(m[i]); return v }
	return time.Duration(n(1))*time.Hour + time.Duration(n(2))*time.Minute + time.Duration(n(3))*time.Second + time.Duration(n(4))*time.Millisecond, true
}

// Read SRT and timestamped WebVTT cues, ignoring styling and cue identifiers.
func parseSubtitles(data string) ([]subtitleCue, error) {
	data = strings.TrimPrefix(data, "\ufeff")
	data = strings.ReplaceAll(strings.ReplaceAll(data, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(data, "\n")
	var cues []subtitleCue
	for i := 0; i < len(lines); i++ {
		left, right, ok := strings.Cut(lines[i], "-->")
		if !ok {
			continue
		}
		fields := strings.Fields(right)
		if len(fields) == 0 {
			continue
		}
		start, ok1 := parseCueTime(left)
		end, ok2 := parseCueTime(fields[0])
		if !ok1 || !ok2 || end <= start {
			continue
		}
		var body []string
		for i+1 < len(lines) && strings.TrimSpace(lines[i+1]) != "" {
			i++
			body = append(body, strings.TrimSpace(lines[i]))
		}
		txt := markup.ReplaceAllString(strings.Join(body, "\n"), "")
		if strings.TrimSpace(txt) != "" {
			cues = append(cues, subtitleCue{start, end, txt})
		}
	}
	if len(cues) == 0 {
		return nil, errors.New("No valid SRT or VTT cues found")
	}
	sort.SliceStable(cues, func(i, j int) bool { return cues[i].start < cues[j].start })
	return cues, nil
}

func decodeSubtitle(data []byte) string {
	if len(data) >= 2 && (data[0] == 0xff && data[1] == 0xfe || data[0] == 0xfe && data[1] == 0xff) {
		little := data[0] == 0xff
		words := make([]uint16, 0, (len(data)-2)/2)
		for i := 2; i+1 < len(data); i += 2 {
			a, b := uint16(data[i]), uint16(data[i+1])
			if little {
				words = append(words, a|b<<8)
			} else {
				words = append(words, a<<8|b)
			}
		}
		return string(utf16.Decode(words))
	}
	if utf8.Valid(data) {
		return string(data)
	}
	v, err := charmap.Windows1252.NewDecoder().Bytes(data)
	if err == nil {
		return string(v)
	}
	return strings.ToValidUTF8(string(data), "�")
}
func subtitleAt(cues []subtitleCue, pos time.Duration) string {
	// Search by start time and retain overlapping cues.
	end := sort.Search(len(cues), func(i int) bool { return cues[i].start > pos })
	var active []string
	for _, cue := range cues[:end] {
		if pos < cue.end {
			active = append(active, cue.text)
		}
	}
	return strings.Join(active, "\n")
}

func (a *app) chooseSubtitle() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Choose subtitle file"})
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
	cues, err := parseSubtitles(decodeSubtitle(data))
	if err != nil {
		return err
	}
	a.cues, a.subtitlePath = cues, path
	a.subtitleIndex = newSubtitleTimeline(cues)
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
	for _, ext := range exts {
		if a.loadSubtitle(stem+ext) == nil {
			return
		}
	}
}

func (a *app) cancelTrack() {
	a.trackID++
	if a.trackCancel != nil {
		a.trackCancel()
		a.trackCancel = nil
		a.notice = ""
	}
}

// Copy the video stream and replace its audio in a temporary local container.
func muxAudio(ctx context.Context, videoPath, audioPath, out string) error {
	return muxAudioProgress(ctx, videoPath, audioPath, out, &ffmpegProgress{})
}
func muxAudioProgress(ctx context.Context, videoPath, audioPath, out string, progress *ffmpegProgress) error {
	videoPath, err := regularLocalMedia(videoPath)
	if err != nil {
		return err
	}
	audioPath, err = regularLocalMedia(audioPath)
	if err != nil {
		return err
	}
	return runMediaConversion(ctx, progress, "-nostdin", "-loglevel", "error", "-nostats", "-progress", "pipe:1", "-stats_period", "0.25", "-y",
		"-protocol_whitelist", "file", "-format_whitelist", localVideoFormats, "-i", videoPath,
		"-protocol_whitelist", "file", "-format_whitelist", "wav,mp3,flac,aac,ogg,mov,matroska,webm,ac3,ape,aiff", "-i", audioPath,
		"-map", "0:V:0", "-map", "1:a:0", "-c:v", "copy", "-c:a", "aac", "-af", "apad", "-shortest", "-f", "matroska", out)
}

func (a *app) switchAudio() {
	if a.p == nil || a.now == "" {
		a.notice = "Custom audio requires a local video."
		return
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Choose custom audio"})
	if err != nil {
		a.notice = err.Error()
		return
	}
	if len(paths) == 0 {
		return
	}
	a.attachAudio(paths[0])
}

func (a *app) attachAudio(audio string) {
	if a.p == nil || a.now == "" {
		a.notice = "Custom audio requires a local video."
		return
	}
	info, err := os.Stat(audio)
	if err != nil || !info.Mode().IsRegular() {
		a.notice = "Audio file is unavailable."
		return
	}
	a.cancelTrack()
	if p := a.advanced(); p != nil {
		if p.AddExternalAudio(audio) {
			a.notice = ""
			a.backendNotice = ""
			a.hud.text = "Adding audio…"
			a.hud.shown = time.Now()
		} else {
			a.notice = "Could not attach the selected audio."
		}
		return
	}
	id, key := a.trackID, a.now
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
	ctx, cancel := context.WithCancel(context.Background())
	a.trackCancel = cancel
	a.notice = "Preparing custom audio…"
	go func() {
		err := muxAudio(ctx, key, audio, lease.path)
		if err == nil && !lease.validOutput() {
			err = errors.New("Temporary audio copy changed or is incomplete.")
		}
		claimed := false
		mygo.RunOnMain(func() {
			defer cancel()
			if id != a.trackID || a.p == nil || a.now != key || err != nil || ctx.Err() != nil {
				lease.release()
				if id == a.trackID {
					a.trackCancel = nil
					if err != nil {
						a.notice = err.Error()
					} else {
						a.notice = "Audio preparation canceled."
					}
				}
				return
			}
			a.trackCancel = nil
			claimed = a.replaceTrackOwned(key, lease.path, audio, lease)
		})
		if !claimed {
			lease.release()
		}
	}()
}

func (a *app) replaceTrack(key, path, audio string) {
	a.replaceTrackOwned(key, path, audio, nil)
}

func (a *app) replaceTrackOwned(key, path, audio string, lease *mediaTemp) bool {
	if a.p == nil || a.now != key || (lease != nil && !lease.validOutput()) {
		return false
	}
	pos, playing := a.p.Position().Seconds(), a.p.Playing()
	cues, sub, delay := a.cues, a.subtitlePath, a.subtitleDelay
	index := a.subtitleIndex
	a.openVideo(key, path)
	if a.p == nil {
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
}

func (a *app) playerNotice() string {
	if a.trackCancel != nil {
		return "Preparing custom audio…"
	}
	if a.notice != "" {
		return fmt.Sprint(a.notice)
	}
	return ""
}
