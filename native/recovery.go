package main

import (
	"context"
	"fmt"
	"github.com/egoist/mygo"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func playbackFailure(k string, err error) (string, bool) {
	if k == "" {
		return "Stream unavailable. Check the address and connection.", false
	}
	if _, statErr := os.Stat(k); statErr != nil {
		if os.IsNotExist(statErr) {
			return "File not found: " + filepath.Base(k), false
		}
		if os.IsPermission(statErr) {
			return "Cannot read file: permission denied.", false
		}
		return "Cannot access file: " + statErr.Error(), false
	}
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "decoder") || strings.Contains(message, "codec"):
		return "A decoder is missing or cannot play this video.", true
	case strings.Contains(message, "permission denied"):
		return "Cannot read file: permission denied.", false
	default:
		return "Playback failed: " + filepath.Base(k), true
	}
}

func (a *app) failed(k string, e error) {
	if k != "" {
		fmt.Fprintln(os.Stderr, "tonton: playback:", e)
	}
	a.queue = nil
	a.retry = ""
	var retry bool
	a.notice, retry = playbackFailure(k, e)
	if retry && a.temp == "" {
		a.retry = k
	}
	if a.temp != "" {
		a.notice = "The temporary compatibility copy could not be played."
	}
}

// Keep the original untouched. No external references or attached pictures.
func compatible(ctx context.Context, k, path string) error {
	return exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-loglevel", "error", "-y", "-protocol_whitelist", "file", "-i", k, "-map", "0:V:0", "-map", "0:a:0?", "-vf", "scale=trunc(iw/2)*2:trunc(ih/2)*2,format=yuv420p", "-c:v", "libvpx", "-deadline", "realtime", "-cpu-used", "6", "-b:v", "3M", "-c:a", "libvorbis", "-ac", "2", "-f", "webm", path).Run()
}
func (a *app) convert() {
	k := a.retry
	if k == "" || a.cancel != nil {
		return
	}
	f, e := os.CreateTemp(a.dir, "compat-*.webm")
	if e != nil {
		a.notice = "Cannot create a temporary video."
		return
	}
	f.Close()
	ctx, cancel := context.WithCancel(context.Background())
	a.pending = f.Name()
	a.cancel = cancel
	a.retry = ""
	a.notice = "Preparing a temporary copy…"
	go func() {
		err := compatible(ctx, k, f.Name())
		claimed := false
		mygo.RunOnMain(func() {
			a.pending = ""
			a.cancel = nil
			defer cancel()
			if err != nil || ctx.Err() != nil {
				os.Remove(f.Name())
				a.notice = "Conversion failed. Check the file and free disk space."
				if ctx.Err() != nil {
					a.notice = ""
				}
				return
			}
			a.openVideo(k, f.Name())
			if a.p != nil {
				a.temp = f.Name()
				claimed = true
			} else {
				os.Remove(f.Name())
			}
		})
		if !claimed {
			os.Remove(f.Name())
		}
	}()
}
