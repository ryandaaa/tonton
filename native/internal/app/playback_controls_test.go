package app

import (
	"strings"
	"testing"
)

func TestSubtitleAppearanceMigration(t *testing.T) {
	dir := t.TempDir()
	a := newApp(dir)
	if a.PlaybackBackend != "System" || a.SubStyle.Size != 40 || a.SubStyle.OverrideASS {
		t.Fatal("defaults")
	}
	a.PlaybackBackend = "Advanced"
	a.updateSubtitleAppearance(subtitleAppearance{Size: 54, Position: 75, Color: "#FFFF00", Background: "#80000000", Encoding: "CP1252", OverrideASS: true})
	a.save()
	b := newApp(dir)
	if b.PlaybackBackend != "Advanced" || b.SubStyle.Size != 54 || b.SubStyle.Encoding != "CP1252" || !b.SubStyle.OverrideASS {
		t.Fatal("settings persistence", b.SubStyle)
	}
	bad := normalizedSubtitleAppearance(subtitleAppearance{Size: 1000, Position: -50, Color: "file:///etc/passwd", Background: "bad", Encoding: "bad"})
	if bad.Size != 40 || bad.Position != 92 || bad.Color != "#FFFFFF" || bad.Encoding != "auto" || strings.Contains(bad.Color, "file:") {
		t.Fatal("unbounded appearance", bad)
	}
}
