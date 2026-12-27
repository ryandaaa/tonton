package main

import (
	"testing"
	"time"
)

// Actually decode high-resolution input and verify source dimensions plus
// visible marker changes. The headless output is intentionally smaller than
// the source; this does not certify 4K display quality or GPU acceleration.
func TestPlaybackHighResolution(t *testing.T) {
	matrixEnabled(t, "MEDIA_HIGHRES")
	for _, tc := range []struct {
		name, size string
		w, h       int
		codec      matrixCase
	}{
		{"1440p-HEVC-Main10", "2560x1440", 2560, 1440, matrixCases[2]},
		{"2160p-H264", "3840x2160", 3840, 2160, matrixCases[0]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := t.TempDir()
			path := matrixFixture(t, d, tc.codec, tc.size, 8)
			a, tt, first := matrixOpen(t, d, path)
			w, h := a.p.Size()
			if w != tc.w || h != tc.h {
				t.Fatalf("decoded source resolution %dx%d, expected %dx%d", w, h, tc.w, tc.h)
			}
			matrixWait(t, a, tt, 5*time.Second, "actual first source color marker", func() bool { return matrixMarker(tt) == 0 })
			forward := matrixSeek(t, a, tt, 5250*time.Millisecond)
			backward := matrixSeek(t, a, tt, 2500*time.Millisecond)
			var diag playbackDiagnostics
			if p, ok := a.p.(diagnosticPlayer); ok {
				diag = p.Diagnostics()
			}
			t.Logf("source=%dx%d first=%v forward=%v backward=%v diag=%+v", w, h, first, forward, backward, diag)
		})
	}
}
