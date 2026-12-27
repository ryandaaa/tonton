package subtitle

import (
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
		cues, err := Parse(Decode(src))
		if err != nil || At(cues, 2*time.Second) != "Café" {
			t.Fatal("encoding failed", err)
		}
	}
}
func TestSubtitleTimelineOverlap(t *testing.T) {
	cues := []Cue{{time.Second, 100 * time.Second, "Long"}, {2 * time.Second, 3 * time.Second, "Brief"}, {99 * time.Second, 102 * time.Second, "End"}}
	idx := NewTimeline(cues)
	for _, v := range []time.Duration{0, time.Second, 2500 * time.Millisecond, 3 * time.Second, 99 * time.Second, 100 * time.Second, 102 * time.Second} {
		if got, want := idx.At(v), At(cues, v); got != want {
			t.Fatal("index mismatch", v, got, want)
		}
	}
}
func BenchmarkSubtitleTimeline(b *testing.B) {
	cues := make([]Cue, 100000)
	for i := range cues {
		cues[i] = Cue{Start: time.Duration(i) * time.Second, End: time.Duration(i+1) * time.Second, Text: "fixture"}
	}
	timeline := NewTimeline(cues)
	b.ResetTimer()
	for range b.N {
		if timeline.At(99999*time.Second) != "fixture" {
			b.Fatal("wrong cue")
		}
	}
}
func TestSubtitles(t *testing.T) {
	cues, err := Parse("\ufeffWEBVTT\r\n\r\nfirst\r\n00:01.000 --> 00:03.000 align:start\r\n<i>Hello</i>\r\nworld\r\n\r\n2\r\n00:00:02,000 --> 00:00:04,000\r\nAgain\r\n")
	if err != nil || len(cues) != 2 {
		t.Fatal(cues, err)
	}
	for _, tc := range []struct {
		at   time.Duration
		want string
	}{
		{0, ""}, {time.Second, "Hello\nworld"}, {2 * time.Second, "Hello\nworld\nAgain"},
		{3 * time.Second, "Again"}, {4 * time.Second, ""}, {1500 * time.Millisecond, "Hello\nworld"},
	} {
		if got := At(cues, tc.at); got != tc.want {
			t.Errorf("%s: %q != %q", tc.at, got, tc.want)
		}
	}
	if _, err := Parse("bad --> timestamps"); err == nil {
		t.Fatal("accepted invalid subtitles")
	}
}
