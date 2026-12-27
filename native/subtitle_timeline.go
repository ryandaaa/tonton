package main

import (
	"sort"
	"strings"
	"time"
)

// Start-sorted cues with prefix maximum end times. Seeking to the end of a
// long subtitle no longer rechecks every historic cue on each frame. The
// prefix handles overlapping dialogue and unusually long cues correctly.
type subtitleTimeline struct {
	cues   []subtitleCue
	maxEnd []time.Duration
}

func newSubtitleTimeline(cues []subtitleCue) *subtitleTimeline {
	if len(cues) == 0 {
		return nil
	}
	index := &subtitleTimeline{cues: cues, maxEnd: make([]time.Duration, len(cues))}
	for i, c := range cues {
		index.maxEnd[i] = c.end
		if i > 0 {
			index.maxEnd[i] = max(index.maxEnd[i-1], c.end)
		}
	}
	return index
}
func (timeline *subtitleTimeline) at(pos time.Duration) string {
	if timeline == nil || len(timeline.cues) == 0 {
		return ""
	}
	end := sort.Search(len(timeline.cues), func(i int) bool { return timeline.cues[i].start > pos })
	start := sort.Search(end, func(i int) bool { return timeline.maxEnd[i] > pos })
	var active []string
	for _, cue := range timeline.cues[start:end] {
		if pos < cue.end {
			active = append(active, cue.text)
		}
	}
	return strings.Join(active, "\n")
}
func (a *app) activeSubtitle(pos time.Duration) string {
	if a.subtitleIndex != nil && len(a.cues) == len(a.subtitleIndex.cues) && len(a.cues) > 0 && &a.cues[0] == &a.subtitleIndex.cues[0] {
		return a.subtitleIndex.at(pos)
	}
	return subtitleAt(a.cues, pos)
}
