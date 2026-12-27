package subtitle

import (
	"sort"
	"strings"
	"time"
)

// Start-sorted cues with prefix maximum end times. Seeking to the end of a
// long subtitle no longer rechecks every historic cue on each frame. The
// prefix handles overlapping dialogue and unusually long cues correctly.
type Timeline struct {
	cues   []Cue
	maxEnd []time.Duration
}

func NewTimeline(cues []Cue) *Timeline {
	if len(cues) == 0 {
		return nil
	}
	index := &Timeline{cues: cues, maxEnd: make([]time.Duration, len(cues))}
	for i, c := range cues {
		index.maxEnd[i] = c.End
		if i > 0 {
			index.maxEnd[i] = max(index.maxEnd[i-1], c.End)
		}
	}
	return index
}
func (timeline *Timeline) At(pos time.Duration) string {
	if timeline == nil || len(timeline.cues) == 0 {
		return ""
	}
	end := sort.Search(len(timeline.cues), func(i int) bool { return timeline.cues[i].Start > pos })
	start := sort.Search(end, func(i int) bool { return timeline.maxEnd[i] > pos })
	var active []string
	for _, cue := range timeline.cues[start:end] {
		if pos < cue.End {
			active = append(active, cue.Text)
		}
	}
	return strings.Join(active, "\n")
}

// Matches reports whether this index belongs to the caller's current cue slice.
func (timeline *Timeline) Matches(cues []Cue) bool {
	return timeline != nil && len(cues) == len(timeline.cues) && len(cues) > 0 && &cues[0] == &timeline.cues[0]
}
