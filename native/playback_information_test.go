package main

import (
	"strings"
	"testing"
)

type infoTestPlayer struct {
	playbackPlayer
	data playbackDiagnostics
}

func (p *infoTestPlayer) Diagnostics() playbackDiagnostics { return p.data }
func (p *infoTestPlayer) Size() (int, int)                 { return 3840, 2160 }

func TestPlaybackInformationRedacted(t *testing.T) {
	t.Setenv("XDG_SESSION_TYPE", "wayland")
	p := &infoTestPlayer{data: playbackDiagnostics{
		Engine: "libmpv", Renderer: "Software surface", Hardware: "Software",
		SurfaceWidth: 1920, SurfaceHeight: 1080, DecodedDrops: 0, OutputDrops: -1, Rendered: 242, UIConsumed: 240, UIReplaced: 2,
	}}
	s := playbackInformation(p)
	for _, expected := range []string{"Platform:", "Engine: libmpv", "Renderer: Software surface", "Decoder: Software", "Source: 3840 × 2160", "Rendered surface: 1920 × 1080", "Output drops: Not reported", "UI received frames: 240", "Session: wayland"} {
		if !strings.Contains(s, expected) {
			t.Fatalf("missing %q in %q", expected, s)
		}
	}
	p.data.Renderer = "OpenGL readback: NVIDIA GeForce RTX 3060/PCIe/SSE2"
	if !strings.Contains(playbackInformation(p), p.data.Renderer) {
		t.Fatal("legitimate renderer label was hidden")
	}
	p.data.Renderer = "https://example.invalid/secret-token"
	p.data.Hardware = "driver\n/home/user/private"
	t.Setenv("XDG_SESSION_TYPE", "private-token")
	s = playbackInformation(p)
	for _, secret := range []string{"example.invalid", "secret-token", "/home/user", "private-token"} {
		if strings.Contains(s, secret) {
			t.Fatalf("private input in diagnostics: %q", s)
		}
	}
	if playbackInformation(nil) != "" {
		t.Fatal("missing player produced data")
	}
}
