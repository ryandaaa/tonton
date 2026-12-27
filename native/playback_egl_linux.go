//go:build linux && (amd64 || arm64)

package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Optional offscreen OpenGL renderer. It still reads back RGBA for MyGo's
// native bitmap API; it is not a zero-copy or hardware-acceleration claim.
// EGL and all GL/mpv render calls stay on the same locked OS thread.
const (
	eglNone                = 0x3038
	eglOpenGL              = 0x30A2
	eglPlatformSurfaceless = 0x31DD
	glRenderer             = 0x1F01
	glFrameBuffer          = 0x8D40
	glFrameBufferComplete  = 0x8CD5
	glTexture2D            = 0x0DE1
	glColorAttachment0     = 0x8CE0
	glRGBA                 = 0x1908
	glRGBA8                = 0x8058
	glUnsignedByte         = 0x1401
)

type eglBindings struct {
	library, glLibrary uintptr
	platformDisplay    func(uint32, uintptr, unsafe.Pointer) uintptr
	initialize         func(uintptr, *int32, *int32) uint32
	bindAPI            func(uint32) uint32
	chooseConfig       func(uintptr, *int32, *uintptr, int32, *int32) uint32
	createSurface      func(uintptr, uintptr, *int32) uintptr
	createContext      func(uintptr, uintptr, uintptr, *int32) uintptr
	makeCurrent        func(uintptr, uintptr, uintptr, uintptr) uint32
	destroySurface     func(uintptr, uintptr) uint32
	destroyContext     func(uintptr, uintptr) uint32
	getProcAddress     func(string) uintptr
	getError           func() uint32
}
type glBindings struct {
	getString          func(uint32) *byte
	getError           func() uint32
	genFrameBuffers    func(int32, *uint32)
	deleteFrameBuffers func(int32, *uint32)
	bindFrameBuffer    func(uint32, uint32)
	genTextures        func(int32, *uint32)
	deleteTextures     func(int32, *uint32)
	bindTexture        func(uint32, uint32)
	activeTexture      func(uint32)
	readBuffer         func(uint32)
	texImage2D         func(uint32, int32, int32, int32, int32, int32, uint32, uint32, unsafe.Pointer)
	texParameter       func(uint32, uint32, int32)
	frameTexture       func(uint32, uint32, uint32, uint32, int32)
	checkFrameBuffer   func(uint32) uint32
	pixelStore         func(uint32, int32)
	readPixels         func(int32, int32, int32, int32, uint32, uint32, unsafe.Pointer)
}

var eglLoader struct {
	once    sync.Once
	api     *eglBindings
	display uintptr
	err     error
}

func loadEGL() (*eglBindings, uintptr, error) {
	eglLoader.once.Do(func() {
		lib, err := purego.Dlopen("libEGL.so.1", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			eglLoader.err = errors.New("EGL is not installed")
			return
		}
		a := &eglBindings{library: lib}
		bindings := []struct {
			name string
			to   any
		}{
			{"eglInitialize", &a.initialize}, {"eglBindAPI", &a.bindAPI}, {"eglChooseConfig", &a.chooseConfig},
			{"eglCreatePbufferSurface", &a.createSurface}, {"eglCreateContext", &a.createContext},
			{"eglMakeCurrent", &a.makeCurrent}, {"eglDestroySurface", &a.destroySurface}, {"eglDestroyContext", &a.destroyContext},
			{"eglGetProcAddress", &a.getProcAddress}, {"eglGetError", &a.getError},
		}
		for _, b := range bindings {
			addr, e := purego.Dlsym(lib, b.name)
			if e != nil {
				eglLoader.err = fmt.Errorf("EGL symbol unavailable: %s", b.name)
				_ = purego.Dlclose(lib)
				return
			}
			purego.RegisterFunc(b.to, addr)
		}
		addr, e := purego.Dlsym(lib, "eglGetPlatformDisplay")
		if e != nil {
			addr = a.getProcAddress("eglGetPlatformDisplayEXT")
		}
		if addr == 0 {
			eglLoader.err = errors.New("surfaceless EGL is unavailable")
			_ = purego.Dlclose(lib)
			return
		}
		purego.RegisterFunc(&a.platformDisplay, addr)
		display := a.platformDisplay(eglPlatformSurfaceless, 0, nil)
		var major, minor int32
		if display == 0 || a.initialize(display, &major, &minor) == 0 {
			eglLoader.err = fmt.Errorf("EGL initialization failed (0x%x)", a.getError())
			_ = purego.Dlclose(lib)
			return
		}
		a.glLibrary, _ = purego.Dlopen("libGL.so.1", purego.RTLD_NOW|purego.RTLD_LOCAL)
		// The shared display is retained for the process; each player frees
		// its own GL resources/context. Terminating the display during another
		// concurrently closing player could invalidate its context.
		eglLoader.api, eglLoader.display = a, display
	})
	return eglLoader.api, eglLoader.display, eglLoader.err
}
func (a *eglBindings) proc(name string) uintptr {
	addr := a.getProcAddress(name)
	if addr == 0 && a.glLibrary != 0 {
		addr, _ = purego.Dlsym(a.glLibrary, name)
	}
	return addr
}

var glCallbackOnce sync.Once
var glProcCallback uintptr

func glResolver(a *eglBindings) uintptr {
	glCallbackOnce.Do(func() {
		glProcCallback = purego.NewCallback(func(_ uintptr, name *byte) uintptr { return a.proc(mpvCString(name, 256)) })
	})
	return glProcCallback
}
func loadGL(a *eglBindings) (*glBindings, error) {
	g := &glBindings{}
	bindings := []struct {
		name string
		to   any
	}{
		{"glGetString", &g.getString}, {"glGetError", &g.getError}, {"glGenFramebuffers", &g.genFrameBuffers},
		{"glDeleteFramebuffers", &g.deleteFrameBuffers}, {"glBindFramebuffer", &g.bindFrameBuffer},
		{"glGenTextures", &g.genTextures}, {"glDeleteTextures", &g.deleteTextures}, {"glBindTexture", &g.bindTexture}, {"glActiveTexture", &g.activeTexture}, {"glReadBuffer", &g.readBuffer},
		{"glTexImage2D", &g.texImage2D}, {"glTexParameteri", &g.texParameter}, {"glFramebufferTexture2D", &g.frameTexture},
		{"glCheckFramebufferStatus", &g.checkFrameBuffer}, {"glPixelStorei", &g.pixelStore}, {"glReadPixels", &g.readPixels},
	}
	for _, b := range bindings {
		addr := a.proc(b.name)
		if addr == 0 {
			return nil, fmt.Errorf("OpenGL symbol unavailable: %s", b.name)
		}
		purego.RegisterFunc(b.to, addr)
	}
	return g, nil
}

type offscreenGL struct {
	egl                       *eglBindings
	gl                        *glBindings
	display, surface, context uintptr
	fb, tex                   uint32
	width, height             int
	description               string
}

func shouldTryOpenGL(mode string) bool {
	if mode == "gl" {
		return true
	}
	if mode == "sw" {
		return false
	}
	// Avoid using Mesa software GL merely because EGL can initialize on a
	// headless CPU. Auto uses GPU only when a render device is actually present.
	devices, _ := filepath.Glob("/dev/dri/renderD*")
	return len(devices) > 0
}
func newOffscreenGL(force bool) (*offscreenGL, error) {
	a, d, e := loadEGL()
	if e != nil {
		return nil, e
	}
	if a.bindAPI(eglOpenGL) == 0 {
		return nil, errors.New("EGL OpenGL binding failed")
	}
	attributes := []int32{0x3033, 1, 0x3040, 8, 0x3024, 8, 0x3023, 8, 0x3022, 8, 0x3021, 8, eglNone}
	var cfg uintptr
	var n int32
	if a.chooseConfig(d, &attributes[0], &cfg, 1, &n) == 0 || n < 1 {
		return nil, errors.New("EGL has no suitable OpenGL pbuffer configuration")
	}
	surfaceAttributes := []int32{0x3057, 1, 0x3056, 1, eglNone}
	surf := a.createSurface(d, cfg, &surfaceAttributes[0])
	if surf == 0 {
		return nil, errors.New("EGL pbuffer creation failed")
	}
	o := &offscreenGL{egl: a, display: d, surface: surf}
	fail := true
	defer func() {
		if fail {
			o.Close()
		}
	}()
	contextAttributes := []int32{0x3098, 3, 0x30FB, 3, eglNone}
	o.context = a.createContext(d, cfg, 0, &contextAttributes[0])
	if o.context == 0 {
		fallback := []int32{eglNone}
		o.context = a.createContext(d, cfg, 0, &fallback[0])
	}
	if o.context == 0 || a.makeCurrent(d, surf, surf, o.context) == 0 {
		return nil, errors.New("EGL OpenGL context creation failed")
	}
	g, e := loadGL(a)
	if e != nil {
		return nil, e
	}
	o.gl = g
	renderer := mpvLabel(mpvCString(g.getString(glRenderer), 256))
	if renderer == "" {
		return nil, errors.New("OpenGL renderer identity unavailable")
	}
	lower := strings.ToLower(renderer)
	if !force && (strings.Contains(lower, "llvmpipe") || strings.Contains(lower, "softpipe") || strings.Contains(lower, "software") || strings.Contains(lower, "swiftshader")) {
		return nil, errors.New("OpenGL is software-rendered; use native software surface")
	}
	o.description = renderer
	fail = false
	return o, nil
}
func (g *offscreenGL) createMPVRenderer(a *mpvAPI, handle uintptr) (uintptr, error) {
	// mpv_opengl_init_params from render_gl.h (libmpv 2.5).
	init := struct{ callback, ctx uintptr }{glResolver(g.egl), 0}
	typ := []byte("opengl\x00")
	params := []mpvRenderParam{{kind: mpvRenderAPI, data: unsafe.Pointer(&typ[0])}, {kind: 2, data: unsafe.Pointer(&init)}, {}}
	var ctx uintptr
	e := a.err(a.renderCreate(&ctx, handle, &params[0]))
	runtime.KeepAlive(typ)
	runtime.KeepAlive(init)
	runtime.KeepAlive(params)
	return ctx, e
}
func (g *offscreenGL) prepare(w, h int) error {
	if g.fb != 0 && w == g.width && h == g.height {
		return nil
	}
	g.freeTarget()
	gl := g.gl
	gl.genTextures(1, &g.tex)
	gl.activeTexture(0x84C0) // GL_TEXTURE0
	gl.bindTexture(glTexture2D, g.tex)
	gl.texParameter(glTexture2D, 0x2801, 0x2601)
	gl.texParameter(glTexture2D, 0x2800, 0x2601)
	gl.texImage2D(glTexture2D, 0, glRGBA8, int32(w), int32(h), 0, glRGBA, glUnsignedByte, nil)
	gl.bindTexture(glTexture2D, 0)
	gl.genFrameBuffers(1, &g.fb)
	gl.bindFrameBuffer(glFrameBuffer, g.fb)
	gl.frameTexture(glFrameBuffer, glColorAttachment0, glTexture2D, g.tex, 0)
	if status := gl.checkFrameBuffer(glFrameBuffer); status != glFrameBufferComplete || gl.getError() != 0 {
		g.freeTarget()
		return errors.New("OpenGL framebuffer incomplete")
	}
	gl.bindFrameBuffer(glFrameBuffer, 0)
	g.width, g.height = w, h
	return nil
}
func (g *offscreenGL) readFrame(a *mpvAPI, ctx uintptr, w, h int, dst []byte) error {
	if len(dst) < w*h*4 {
		return errors.New("OpenGL output buffer too small")
	}
	if e := g.prepare(w, h); e != nil {
		return e
	}
	fbo := struct{ fbo, width, height, internalFormat int32 }{int32(g.fb), int32(w), int32(h), glRGBA8}
	flip := int32(1)
	params := []mpvRenderParam{{kind: 3, data: unsafe.Pointer(&fbo)}, {kind: 4, data: unsafe.Pointer(&flip)}, {}}
	e := a.err(a.render(ctx, &params[0]))
	runtime.KeepAlive(params)
	runtime.KeepAlive(fbo)
	runtime.KeepAlive(flip)
	if e != nil {
		return e
	}
	gl := g.gl
	gl.bindFrameBuffer(glFrameBuffer, g.fb)
	gl.readBuffer(glColorAttachment0)
	gl.pixelStore(0x0D05, 1) // GL_PACK_ALIGNMENT
	gl.pixelStore(0x0D02, 0) // GL_PACK_ROW_LENGTH
	gl.readPixels(0, 0, int32(w), int32(h), glRGBA, glUnsignedByte, unsafe.Pointer(&dst[0]))
	runtime.KeepAlive(dst)
	gl.pixelStore(0x0D05, 4) // restore GL default alignment
	gl.bindFrameBuffer(glFrameBuffer, 0)
	if v := gl.getError(); v != 0 {
		return fmt.Errorf("OpenGL readback failed (0x%x)", v)
	}
	return nil
}
func (g *offscreenGL) freeTarget() {
	if g.gl == nil {
		return
	}
	if g.fb != 0 {
		g.gl.deleteFrameBuffers(1, &g.fb)
		g.fb = 0
	}
	if g.tex != 0 {
		g.gl.deleteTextures(1, &g.tex)
		g.tex = 0
	}
}
func (g *offscreenGL) Close() {
	if g.egl == nil {
		return
	}
	if g.context != 0 {
		g.freeTarget()
		g.egl.makeCurrent(g.display, 0, 0, 0)
		g.egl.destroyContext(g.display, g.context)
		g.context = 0
	}
	if g.surface != 0 {
		g.egl.destroySurface(g.display, g.surface)
		g.surface = 0
	}
}
