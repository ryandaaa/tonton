package app

import "tonton/internal/subtitle"

import "time"

func (a *app) activeSubtitle(pos time.Duration) string {
	if a.subtitleIndex.Matches(a.cues) {
		return a.subtitleIndex.At(pos)
	}
	return subtitle.At(a.cues, pos)
}
