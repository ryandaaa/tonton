//go:build linux && (amd64 || arm64)

package app

import (
	"github.com/egoist/mygo/ui"
	"image"
	"runtime"
	"time"
	"unsafe"
)

func (p *mpvPlayer) renderLoop(mode string, init chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(p.renderDone)
	a := p.api
	var gl *offscreenGL
	var ctx uintptr
	if shouldTryOpenGL(mode) {
		var e error
		gl, e = newOffscreenGL(mode == "gl")
		if e == nil {
			ctx, e = gl.createMPVRenderer(a, p.handle)
			if e != nil {
				gl.Close()
				gl = nil
			}
		}
		if e != nil && mode == "gl" {
			init <- e
			return
		}
	}
	if gl == nil {
		// libmpv SW renderer works on a headless Debian system without EGL.
		apiType := []byte{'s', 'w', 0}
		params := []mpvRenderParam{{kind: mpvRenderAPI, data: unsafe.Pointer(&apiType[0])}, {}}
		e := a.err(a.renderCreate(&ctx, p.handle, &params[0]))
		runtime.KeepAlive(apiType)
		runtime.KeepAlive(params)
		if e != nil {
			init <- e
			return
		}
		p.rendererKind, p.rendererDescription = "sw", "Software surface"
	} else {
		p.rendererKind, p.rendererDescription = "gl", "OpenGL readback: "+gl.description
	}
	p.renderer = ctx
	cb, wakeID := mpvRegisterWake(p.renderSignal)
	a.renderWake(ctx, cb, wakeID)
	defer func() {
		a.renderWake(ctx, 0, 0)
		mpvWakeRegistry.Delete(wakeID)
		a.renderFree(ctx)
		if gl != nil {
			gl.Close()
		}
	}()
	init <- nil

	var swapRow []byte
	var oldTarget uint64
	var failures int
	rgb := []byte{'r', 'g', 'b', '0', 0}
	for {
		select {
		case <-p.stop:
			return
		case <-p.renderSignal:
		}
		select {
		case <-p.stop:
			return
		default:
		}
		flags := a.renderUpdate(ctx)
		target := p.target.Load()
		resized := target != oldTarget
		stale := p.staleSurface.Load()
		epoch := p.redrawWanted.Load()
		forced := epoch != p.redrawDone.Load()
		if flags&1 == 0 && ((!resized && !stale && !forced) || !p.frameReady.Load()) {
			continue
		}
		if gl == nil && p.Playing() && p.frameReady.Load() && p.surfaceHidden.Load() {
			// The actual native window is hidden/minimized. Maintain decoder
			// timing without rendering into visible pixels.
			if flags&1 != 0 {
				skip := int32(1)
				params := []mpvRenderParam{{kind: 13, data: unsafe.Pointer(&skip)}, {}}
				if a.render(ctx, &params[0]) >= 0 {
					p.hiddenSkipped.Add(1)
				}
				runtime.KeepAlive(skip)
				runtime.KeepAlive(params)
			}
			p.staleSurface.Store(true)
			continue
		}
		w, h := int(target>>32), int(target&0xffffffff)
		if w < 2 || h < 2 {
			continue
		}
		// Width is rounded to sixteen pixels; the aligned contiguous RGBA
		// allocation is borrowed directly by MyGo's bitmap. No frame-sized
		// staging copy is required for the CPU renderer.
		frame := p.frameBuffer(w, h)
		stride := uintptr(frame.Stride)
		var renderErr error
		if gl != nil {
			renderErr = gl.readFrame(a, ctx, w, h, frame.Pix)
			// GL reads framebuffer rows from bottom to top. Flip in place
			// using just one row of temporary storage.
			if renderErr == nil {
				if cap(swapRow) < frame.Stride {
					swapRow = make([]byte, frame.Stride)
				}
				rowSize := frame.Stride
				swapRow = swapRow[:rowSize]
				for y := 0; y < h/2; y++ {
					top := frame.Pix[y*rowSize : (y+1)*rowSize]
					bottom := frame.Pix[(h-1-y)*rowSize : (h-y)*rowSize]
					copy(swapRow, top)
					copy(top, bottom)
					copy(bottom, swapRow)
				}
			}
		} else {
			sz := [2]int32{int32(w), int32(h)}
			params := []mpvRenderParam{
				{kind: mpvRenderSize, data: unsafe.Pointer(&sz[0])},
				{kind: mpvRenderFormat, data: unsafe.Pointer(&rgb[0])},
				{kind: mpvRenderStride, data: unsafe.Pointer(&stride)},
				{kind: mpvRenderPointer, data: unsafe.Pointer(&frame.Pix[0])}, {},
			}
			renderErr = a.err(a.render(ctx, &params[0]))
			runtime.KeepAlive(rgb)
			runtime.KeepAlive(params)
		}
		runtime.KeepAlive(frame)
		if renderErr != nil {
			p.recycleFrame(frame)
			failures++
			if failures >= 3 {
				message := "Video renderer failed: " + renderErr.Error()
				p.renderFailure.Store(&message)
			}
			continue
		}
		failures = 0
		oldTarget = target
		p.renderedTarget.Store(target)
		p.redrawDone.Store(epoch)
		p.staleSurface.Store(false)
		// rgb0's final channel is undefined; always publish opaque RGBA.
		for i := 3; i < len(frame.Pix); i += 4 {
			frame.Pix[i] = 255
		}
		p.frameMu.Lock()
		if p.latest != nil {
			p.uiReplaced.Add(1)
			p.recycleFrameLocked(p.latest)
		}
		p.latest = frame
		p.frameMu.Unlock()
		p.frameReady.Store(true)
		p.frameCount.Add(1)
		if !p.surfaceHidden.Load() && !p.closing.Load() {
			if notify := p.frameNotifier.Load(); notify != nil {
				(*notify)()
			}
		}
	}
}

const maxFreeFrameBytes int64 = 48 << 20

func (p *mpvPlayer) frameBuffer(w, h int) *image.RGBA {
	p.frameMu.Lock()
	for len(p.freeFrames) > 0 {
		i := len(p.freeFrames) - 1
		frame := p.freeFrames[i]
		p.freeFrames[i] = nil
		p.freeFrames = p.freeFrames[:i]
		p.freeFrameBytes -= int64(len(frame.Pix))
		if frame.Rect.Dx() == w && frame.Rect.Dy() == h {
			p.frameMu.Unlock()
			return frame
		}
	}
	p.frameMu.Unlock()
	// Never allocate a large new surface while the UI needs the mailbox lock.
	size := w * h * 4
	raw := make([]byte, size+63)
	offset := int((-uintptr(unsafe.Pointer(&raw[0]))) & 63)
	return &image.RGBA{Pix: raw[offset : offset+size], Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
}
func (p *mpvPlayer) recycleFrameLocked(frame *image.RGBA) {
	if frame == nil {
		return
	}
	size := int64(len(frame.Pix))
	if len(p.freeFrames) < 3 && size <= maxFreeFrameBytes-p.freeFrameBytes {
		p.freeFrames = append(p.freeFrames, frame)
		p.freeFrameBytes += size
	}
}
func (p *mpvPlayer) recycleFrame(frame *image.RGBA) {
	p.frameMu.Lock()
	defer p.frameMu.Unlock()
	p.recycleFrameLocked(frame)
}

func (p *mpvPlayer) releaseRetiredFrames() {
	p.frameMu.Lock()
	p.latest, p.displayed = nil, nil
	p.freeFrames = nil
	p.freeFrameBytes = 0
	p.frameMu.Unlock()
}

// UI-thread ownership, just as Surface and Bitmap.Update. Do not destroy
// the Bitmap itself: a previously built scene may still have its own
// reference while the next native frame is being drawn.
func (p *mpvPlayer) RetireSurface() {
	p.bitmap = nil
}

// Called on the UI owner. Allocate outside the mailbox lock and copy the
// exact consumed raster (video plus any native subtitle/letterbox), never
// an unconsumed frame or a later-recycled buffer.
func (p *mpvPlayer) CaptureDisplayedFrame() *image.RGBA {
	p.frameMu.Lock()
	src := p.displayed
	if p.closing.Load() || !validCapturedFrame(src) {
		p.frameMu.Unlock()
		return nil
	}
	bounds := src.Bounds()
	p.frameMu.Unlock()
	out := image.NewRGBA(bounds)
	p.frameMu.Lock()
	defer p.frameMu.Unlock()
	if p.closing.Load() || p.displayed != src {
		return nil
	}
	copy(out.Pix, src.Pix[:len(out.Pix)])
	return out
}
func surfaceSize(w, h float32) (int, int) { return surfaceSizeQuality(w, h, videoQualityAuto) }
func surfaceSizeQuality(w, h float32, quality int) (int, int) {
	maxW, maxH := 1920, 1080
	switch quality {
	case videoQualityPerformance:
		maxW, maxH = 1280, 720
	case videoQualityFull:
		maxW, maxH = 3840, 2160
	}
	wi, hi := max(2, int(w)), max(2, int(h))
	if scale := min(1., min(float64(maxW)/float64(wi), float64(maxH)/float64(hi))); scale < 1 {
		wi = max(2, int(float64(wi)*scale))
		hi = max(2, int(float64(hi)*scale))
	}
	wi = min(maxW, max(16, (wi+15)&^15))
	return wi, hi
}

func (p *mpvPlayer) requestRedraw() {
	p.redrawWanted.Add(1)
	select {
	case p.renderSignal <- struct{}{}:
	default:
	}
}
func (p *mpvPlayer) SetFrameNotifier(notify func()) {
	if notify == nil {
		p.frameNotifier.Store(nil)
		return
	}
	if p.closing.Load() {
		return
	}
	p.frameNotifier.Store(&notify)
}
func (p *mpvPlayer) SetSurfaceHidden(hidden bool) {
	if previous := p.surfaceHidden.Swap(hidden); previous && !hidden {
		p.requestRedraw()
	}
}
func (p *mpvPlayer) Surface(c *ui.Context, w, h float32) ui.Element {
	if p.closing.Load() {
		return ui.Row(c).Absolute().Left(0).Top(0).Size(w, h).Background(ui.Hex("#000000"))
	}
	wi, hi := surfaceSizeQuality(w*c.Zoom(), h*c.Zoom(), int(p.quality.Load()))
	target := uint64(wi)<<32 | uint64(hi)
	if p.target.Swap(target) != target {
		p.requestRedraw()
	} else if p.staleSurface.Load() || p.redrawWanted.Load() != p.redrawDone.Load() {
		select {
		case p.renderSignal <- struct{}{}:
		default:
		}
	}
	p.frameMu.Lock()
	frame := p.latest
	p.latest = nil
	p.frameMu.Unlock()
	if frame != nil {
		p.uiConsumed.Add(1)
		if p.bitmap == nil {
			p.bitmap = ui.NewBitmap(frame)
		} else {
			p.bitmap.Update(frame)
		}
		p.frameMu.Lock()
		if !p.closing.Load() {
			p.recycleFrameLocked(p.displayed)
			p.displayed = frame
		}
		p.frameMu.Unlock()
	}
	if p.Playing() && p.frameNotifier.Load() == nil {
		// Headless Tester and other non-window users still need a timer.
		// Real MyGo windows instead receive coalesced frame notifications.
		c.After(16 * time.Millisecond)
	}
	if p.bitmap == nil {
		return ui.Row(c).Absolute().Left(0).Top(0).Size(w, h).Background(ui.Hex("#000000"))
	}
	return ui.Image(c, p.bitmap).Absolute().Left(0).Top(0).Size(w, h).Fit(ui.Contain)
}
