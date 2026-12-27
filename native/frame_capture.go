package main

import (
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo"
)

type displayedFrameCapturer interface {
	CaptureDisplayedFrame() *image.RGBA
}
type frameCaptureJob struct{ done chan struct{} }

func frameCaptureName(title string, at time.Duration) string {
	name := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`/\:*?"<>|`, r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(title, "�"))
	name = strings.Trim(strings.Join(strings.Fields(name), " "), " .")
	runes := []rune(name)
	if len(runes) > 80 {
		name = string(runes[:80])
	}
	if name == "" {
		name = "Tonton"
	}
	seconds := int64(max(at, 0) / time.Second)
	return fmt.Sprintf("%s %02d-%02d-%02d.png", name, seconds/3600, seconds/60%60, seconds%60)
}

func validCapturedFrame(f *image.RGBA) bool {
	if f == nil || f.Rect.Min != (image.Point{}) {
		return false
	}
	w, h := f.Rect.Dx(), f.Rect.Dy()
	if w <= 0 || w > 3840 || h <= 0 || h > 2160 || f.Stride != w*4 {
		return false
	}
	return len(f.Pix) >= w*h*4
}

// Encode to a private temporary sibling and publish without replacing any
// existing file. On a filesystem without hard links, O_EXCL is a safe
// fallback; only a destination we actually created is cleaned on error.
func writeCapturedFrame(path string, f *image.RGBA) error {
	if !validCapturedFrame(f) {
		return errors.New("No displayed video frame")
	}
	if _, err := os.Lstat(path); err == nil {
		return errors.New("Choose a new filename; the destination already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tonton-frame-*.png")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	err = encoder.Encode(tmp, f)
	if err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = os.Link(name, path); err == nil {
		return nil
	} else if errors.Is(err, os.ErrExist) {
		return errors.New("Choose a new filename; the destination already exists")
	}
	src, err := os.Open(name)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	identity, _ := dst.Stat()
	_, err = io.Copy(dst, src)
	if err == nil {
		err = dst.Sync()
	}
	closeErr = dst.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil && identity != nil {
		if current, e := os.Lstat(path); e == nil && os.SameFile(identity, current) {
			_ = os.Remove(path)
		}
	}
	return err
}

func (a *app) saveDisplayedFrame() {
	if a.win == nil || a.win.IsDestroyed() {
		return
	}
	if a.frameCapture != nil {
		a.notice = "A frame is already being saved."
		return
	}
	p, ok := a.p.(displayedFrameCapturer)
	if !ok {
		return
	}
	frame := p.CaptureDisplayedFrame()
	if !validCapturedFrame(frame) {
		a.notice = "Wait until the first video frame is visible."
		return
	}
	defaultName := frameCaptureName(a.items[a.now].Name, a.p.Position())
	if home, e := os.UserHomeDir(); e == nil && home != "" {
		folder := filepath.Join(home, "Pictures")
		if info, e := os.Stat(folder); e != nil || !info.IsDir() {
			folder = home
		}
		defaultName = filepath.Join(folder, defaultName)
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: "Save frame", DefaultPath: defaultName, Filters: []mygo.FileFilter{{Name: "PNG image", Extensions: []string{"png"}}}})
	if err != nil {
		a.notice = "Could not open the save dialog."
		return
	}
	if path == "" || a.win == nil || a.win.IsDestroyed() {
		return
	}
	if strings.ToLower(filepath.Ext(path)) != ".png" {
		path += ".png"
	}
	job := &frameCaptureJob{done: make(chan struct{})}
	a.frameCapture = job
	go func() {
		e := writeCapturedFrame(path, frame)
		close(job.done)
		mygo.RunOnMain(func() {
			if a.frameCapture != job {
				return
			}
			a.frameCapture = nil
			if e != nil {
				a.notice = "Could not save frame. " + e.Error()
			} else if a.p != nil {
				a.notice = ""
				a.hud.text = "Frame saved"
				a.hud.shown = time.Now()
			} else {
				a.notice = "Frame saved"
			}
			if a.win != nil && !a.win.IsDestroyed() {
				a.win.Invalidate()
			}
		})
	}()
}
func (a *app) finishFrameCapture() {
	if job := a.frameCapture; job != nil {
		select {
		case <-job.done:
		case <-time.After(3 * time.Second):
		}
	}
}
