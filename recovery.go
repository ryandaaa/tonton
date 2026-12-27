package main

import (
	"context"
	"fmt"
	"github.com/egoist/mygo"
	"os"
	"os/exec"
	"path/filepath"
)

func (a *app) failed(k string, e error) {
	if k != "" {
		fmt.Fprintln(os.Stderr, "tonton: playback:", e)
	}
	a.queue = nil
	a.retry = ""
	if k == "" {
		a.notice = "Stream unavailable. Check the address or try another source."
		return
	}
	a.notice = "Cannot play " + filepath.Base(k)
	if a.temp == "" {
		a.retry = k
	} else {
		a.notice = "This video could not be decoded even after conversion."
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
