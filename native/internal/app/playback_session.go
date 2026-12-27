package app

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
)

func (a *app) play(k string) {
	if a.openVideo(k, k) {
		a.clearQueue()
	}
}
func (a *app) openVideo(k, path string) bool {
	return a.openVideoChecked(k, path, nil, nil, false)
}
func (a *app) openVideoChecked(k, path string, verify func() error, reject func(playbackPlayer), startPaused bool) bool {
	if a.cancel != nil {
		return false
	}
	// Refuse a stale/unmounted source or malformed URL before touching an
	// existing player. Runtime errors still flow through the recovery UI.
	if err := a.validateLibraryPlaybackPath(k); err != nil {
		a.notice = err.Error()
		return false
	}
	remote := strings.HasPrefix(k, "https://") || strings.HasPrefix(k, "http://")
	var hostname string
	var source *mediaSourceIdentity
	if remote {
		u, err := url.Parse(k)
		if err != nil || u.Hostname() == "" || u.User != nil || u.Scheme != "https" && u.Scheme != "http" {
			a.notice = "Enter an HTTP or HTTPS video URL"
			return false
		}
		hostname = u.Hostname()
	} else {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			if err == nil {
				err = fmt.Errorf("File is not a regular video")
			}
			if a.p == nil {
				a.failed(k, err)
			} else {
				a.notice, _ = playbackFailure(k, err)
			}
			return false
		}
		identity, err := captureMediaSource(k)
		if err != nil {
			a.notice = err.Error()
			return false
		}
		source = &identity
	}
	// Both engines initially hold playback until the player surface or
	// explicit Play() starts it. Keep the old player if creation fails.
	if remote {
		path = k
	}
	next, err := openPlayback(path, remote, a.PlaybackBackend, a.HardwareDecode)
	if err != nil {
		if a.p == nil {
			a.failed(k, err)
		} else {
			a.notice, _ = playbackFailure(k, err)
		}
		return false
	}
	// The original source (and a conversion lease, if provided) must
	// still be the validated files after candidate creation. Reject only
	// the candidate, leaving the existing decoder and state intact.
	var changed error
	if source != nil {
		changed = a.validateLibraryPlaybackPath(k)
		if changed == nil {
			changed = verifyMediaSources(*source)
		}
	}
	if changed == nil && verify != nil {
		changed = verify()
	}
	if changed != nil {
		next.Close()
		if reject != nil {
			reject(next)
		}
		a.notice = changed.Error()
		return false
	}
	// The new player owns its decoder now. Close the previous player only
	// after the new engine has been successfully constructed.
	a.stop()
	a.retry, a.retryStream, a.notice = "", "", ""
	a.p = next
	if p, ok := next.(videoQualityControls); ok && a.RenderQuality != videoQualityAuto {
		p.SetRenderQuality(a.RenderQuality)
	}
	if a.win != nil {
		if p, ok := next.(frameNoticePlayer); ok {
			// MyGo Window.Invalidate is asynchronous, goroutine-safe and
			// coalesces multiple requests before the next native frame.
			p.SetFrameNotifier(a.win.Invalidate)
		}
	}
	a.syncSurfaceVisibility()
	a.originalMedia = source
	if remote {
		a.activeStream = path
		k = ""
		a.items[""] = film{Name: hostname}
	} else {
		a.activeStream = ""
	}
	a.now = k
	if k != "" {
		if _, ok := a.items[k]; !ok {
			a.items[k] = identify(k)
		}
	}
	a.loaded = false
	a.motion = time.Now()
	a.last = a.motion
	a.seek = 0
	a.p.SetVolume(a.Volume)
	if startPaused {
		a.pausedOnLoad = true
		a.p.Pause()
	} else {
		a.p.Play()
	}
	if k != "" && path == k {
		if a.advanced() != nil {
			a.pendingSidecar = k
		} else {
			a.loadSidecar(k)
		}
	}
	if k != "" {
		a.Recent = append([]string{k}, remove(a.Recent, k)...)
		a.When[k] = time.Now().Unix()
		a.save()
	}
	a.desktopMediaChanged()
	return true
}
func (a *app) stop() {
	a.hud = playerHUD{}
	a.activeStream = ""
	a.cancelTrack()
	a.audioPath, a.subtitlePath = "", ""
	a.cues = nil
	a.subtitleIndex = nil
	a.subtitleDelay, a.audioDelay = 0, 0
	a.pendingSidecar, a.backendNotice = "", ""
	a.pausedOnLoad = false
	if a.p == nil {
		return
	}
	if a.loaded && a.now != "" {
		a.recordPlaybackProgress(a.now, a.p.Position().Seconds(), a.p.Ended())
	}
	a.p.Close()
	if retired, ok := a.p.(retiredSurfacePlayer); ok {
		retired.RetireSurface()
	}
	a.releaseMediaTemp(a.p)
	a.p = nil
	a.desktopMediaChanged()
	a.save()
	if a.watchPending {
		a.watchPending = false
		if a.win != nil {
			a.refreshLibrary(false)
		}
	}
}
