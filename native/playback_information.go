package main

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
)

// Package builds provide this through -ldflags -X. Source builds remain explicit.
var buildVersion = "development"

type playbackInfoRow struct {
	label, value string
}

func diagnosticText(value string) string {
	// Renderer and driver names are expected to be short native labels,
	// never URLs, file paths, source metadata or device endpoint IDs.
	// A slash inside an actual GPU label is legitimate (e.g.
	// NVIDIA .../PCIe/SSE2); don't hide that hardware information.
	value = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, value))
	lower := strings.ToLower(value)
	if value == "" || len([]rune(value)) > 160 || strings.Contains(lower, "://") ||
		strings.HasPrefix(lower, "file:") || strings.HasPrefix(value, "/") ||
		strings.Contains(value, " /") || strings.ContainsAny(value, "\\@?=") {
		return "Not reported"
	}
	return value
}

func playbackInfoCount(v int64) string {
	if v < 0 {
		return "Not reported"
	}
	return strconv.FormatInt(v, 10)
}

func playbackInfoRows(player playbackPlayer) []playbackInfoRow {
	p, ok := player.(diagnosticPlayer)
	if !ok {
		return nil
	}
	d := p.Diagnostics()
	rows := []playbackInfoRow{
		{"Engine", diagnosticText(d.Engine)},
		{"Renderer", diagnosticText(d.Renderer)},
		{"Decoder", diagnosticText(d.Hardware)},
	}
	w, h := player.Size()
	if w > 0 && h > 0 {
		rows = append(rows, playbackInfoRow{"Source", fmt.Sprintf("%d × %d", w, h)})
	}
	if d.SurfaceWidth > 0 && d.SurfaceHeight > 0 {
		rows = append(rows, playbackInfoRow{"Rendered surface", fmt.Sprintf("%d × %d", d.SurfaceWidth, d.SurfaceHeight)})
	}
	if out, ok := player.(audioOutputControls); ok && out.AudioOutputDriver() != "" {
		rows = append(rows, playbackInfoRow{"Audio driver", diagnosticText(out.AudioOutputDriver())})
	}
	rows = append(rows,
		playbackInfoRow{"Decoder drops", playbackInfoCount(d.DecodedDrops)},
		playbackInfoRow{"Output drops", playbackInfoCount(d.OutputDrops)},
		playbackInfoRow{"Rendered frames", strconv.FormatUint(d.Rendered, 10)},
		playbackInfoRow{"UI received frames", strconv.FormatUint(d.UIConsumed, 10)},
		playbackInfoRow{"Replaced UI frames", strconv.FormatUint(d.UIReplaced, 10)},
		playbackInfoRow{"Hidden frames skipped", strconv.FormatUint(d.HiddenSkipped, 10)},
	)
	return rows
}

// Format only literal diagnostic fields; do not include path, media title,
// URLs, selected audio device IDs, user configuration or environment dumps.
func playbackInformation(player playbackPlayer) string {
	rows := playbackInfoRows(player)
	if len(rows) == 0 {
		return ""
	}
	var out strings.Builder
	fmt.Fprintf(&out, "Tonton %s playback information\nPlatform: %s/%s\n", buildVersion, runtime.GOOS, runtime.GOARCH)
	switch os.Getenv("XDG_SESSION_TYPE") {
	case "wayland", "x11":
		fmt.Fprintf(&out, "Session: %s\n", os.Getenv("XDG_SESSION_TYPE"))
	}
	for _, row := range rows {
		fmt.Fprintf(&out, "%s: %s\n", row.label, row.value)
	}
	return out.String()
}

func (a *app) copyPlaybackInformation(player playbackPlayer) bool {
	if a.p != player || a.win == nil {
		return false
	}
	info := playbackInformation(player)
	if info == "" {
		return false
	}
	if err := mygo.Clipboard.Write(transfer.TextData(info)); err != nil {
		a.hud.text = "Could not copy playback information"
		a.hud.shown = time.Now()
		return false
	}
	a.opened = false
	a.hud.text = "Playback information copied"
	a.hud.shown = time.Now()
	return true
}
