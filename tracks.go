package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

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
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Choose SRT or VTT subtitles"})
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
	if ext != ".srt" && ext != ".vtt" {
		return errors.New("Choose an SRT or VTT subtitle file.")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return errors.New("Cannot read subtitle file.")
	}
	cues, err := parseSubtitles(string(data))
	if err != nil {
		return err
	}
	a.cues, a.subtitlePath = cues, path
	a.subtitleDelay = 0
	a.notice = ""
	return nil
}

// Only exact sidecar names are loaded automatically. An explicitly selected
// subtitle always replaces this choice.
func (a *app) loadSidecar(path string) {
	stem := strings.TrimSuffix(path, filepath.Ext(path))
	for _, ext := range []string{".srt", ".vtt"} {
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
	return exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-loglevel", "error", "-y",
		"-protocol_whitelist", "file", "-i", videoPath, "-protocol_whitelist", "file", "-i", audioPath,
		"-map", "0:V:0", "-map", "1:a:0", "-c:v", "copy", "-c:a", "aac", "-af", "apad", "-shortest", "-f", "matroska", out).Run()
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
	audio := paths[0]
	info, err := os.Stat(audio)
	if err != nil || !info.Mode().IsRegular() {
		a.notice = "Audio file is unavailable."
		return
	}
	a.cancelTrack()
	id, key := a.trackID, a.now
	f, err := os.CreateTemp("", "tonton-audio-*.mkv")
	if err != nil {
		a.notice = "Cannot create temporary audio copy."
		return
	}
	f.Close()
	ctx, cancel := context.WithCancel(context.Background())
	a.trackCancel = cancel
	a.notice = "Preparing custom audio…"
	go func() {
		err := muxAudio(ctx, key, audio, f.Name())
		claimed := false
		mygo.RunOnMain(func() {
			defer cancel()
			if id != a.trackID || a.p == nil || a.now != key || err != nil {
				os.Remove(f.Name())
				if id == a.trackID {
					a.trackCancel = nil
					a.notice = "Could not prepare audio. Check the files and free disk space."
				}
				return
			}
			a.trackCancel = nil
			a.replaceTrack(key, f.Name(), audio)
			claimed = true
		})
		if !claimed {
			os.Remove(f.Name())
		}
	}()
}

func (a *app) replaceTrack(key, path, audio string) {
	if a.p == nil || a.now != key {
		if path != key {
			os.Remove(path)
		}
		return
	}
	pos, playing := a.p.Position().Seconds(), a.p.Playing()
	cues, sub, delay := a.cues, a.subtitlePath, a.subtitleDelay
	a.openVideo(key, path)
	if a.p == nil {
		if path != key {
			os.Remove(path)
		}
		return
	}
	a.Pos[key] = pos
	a.cues, a.subtitlePath, a.audioPath = cues, sub, audio
	a.subtitleDelay = delay
	a.pausedOnLoad = !playing
	if path != key {
		a.temp = path
	}
	a.notice = ""
}

func (a *app) originalAudio() {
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
