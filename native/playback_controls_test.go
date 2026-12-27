package main

import (
	"strings"
	"testing"
	"time"
)

func TestSubtitleEncoding(t *testing.T) {
	text := "1\n00:00:01,000 --> 00:00:03,000\nCafé\n"
	cp := []byte("1\n00:00:01,000 --> 00:00:03,000\nCaf\xe9\n")
	le := []byte{0xff, 0xfe}
	be := []byte{0xfe, 0xff}
	for _, r := range text {
		le = append(le, byte(r), byte(r>>8))
		be = append(be, byte(r>>8), byte(r))
	}
	for _, src := range [][]byte{[]byte(text), cp, le, be} {
		cues, err := parseSubtitles(decodeSubtitle(src))
		if err != nil || subtitleAt(cues, 2*time.Second) != "Café" {
			t.Fatal("encoding failed", err)
		}
	}
}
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

func TestSubtitleTimelineOverlap(t *testing.T) {
	cues := []subtitleCue{{time.Second, 100 * time.Second, "Long"}, {2 * time.Second, 3 * time.Second, "Brief"}, {99 * time.Second, 102 * time.Second, "End"}}
	idx := newSubtitleTimeline(cues)
	for _, v := range []time.Duration{0, time.Second, 2500 * time.Millisecond, 3 * time.Second, 99 * time.Second, 100 * time.Second, 102 * time.Second} {
		if got, want := idx.at(v), subtitleAt(cues, v); got != want {
			t.Fatal("index mismatch", v, got, want)
		}
	}
}
func BenchmarkSubtitleTimeline(b *testing.B) {
	cues := make([]subtitleCue, 100000)
	for i := range cues {
		cues[i] = subtitleCue{start: time.Duration(i) * time.Second, end: time.Duration(i+1) * time.Second, text: "fixture"}
	}
	timeline := newSubtitleTimeline(cues)
	b.ResetTimer()
	for range b.N {
		if timeline.at(99999*time.Second) != "fixture" {
			b.Fatal("wrong cue")
		}
	}
}
