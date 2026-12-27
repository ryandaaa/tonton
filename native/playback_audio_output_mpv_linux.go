//go:build linux && (amd64 || arm64)

package main

import (
	"os"
	"strconv"
	"strings"
)

func readMPVAudioOutputs(a *mpvAPI, h uintptr) audioOutputSnapshot {
	snapshot := audioOutputSnapshot{requested: a.str(h, "audio-device"), driver: mpvLabel(a.str(h, "current-ao"))}
	if snapshot.requested == "" {
		snapshot.requested = "auto"
	}
	// Explicit null-audio test mode has no device output to enumerate;
	// normal playback never takes this branch.
	if os.Getenv("TONTON_MPV_NULL_AUDIO") == "1" {
		return snapshot
	}
	n := int(min(128, max(0, a.integer(h, "audio-device-list/count"))))
	snapshot.devices = make([]audioOutputDevice, 0, n)
	seen := map[string]bool{}
	for i := 0; i < n; i++ {
		prefix := "audio-device-list/" + strconv.Itoa(i) + "/"
		id := a.str(h, prefix+"name")
		if !validAudioOutputID(id) || seen[id] {
			continue
		}
		label := mpvLabel(a.str(h, prefix+"description"))
		if strings.TrimSpace(label) == "" {
			_, label, _ = strings.Cut(id, "/")
			label = mpvLabel(label)
		}
		if label == "" {
			continue
		}
		seen[id] = true
		snapshot.devices = append(snapshot.devices, audioOutputDevice{ID: id, Name: label})
	}
	return snapshot
}
func (p *mpvPlayer) AudioOutputs() []audioOutputDevice {
	// Return an immutable copy rather than allowing callers to mutate the
	// native control worker's published snapshot.
	rows := p.state().audioOutput.devices
	return append([]audioOutputDevice(nil), rows...)
}
func (p *mpvPlayer) RequestedAudioOutput() string { return p.state().audioOutput.requested }
func (p *mpvPlayer) AudioOutputDriver() string    { return p.state().audioOutput.driver }
func (p *mpvPlayer) SelectAudioOutput(id string) bool {
	state := p.state()
	if !state.ready || p.closing.Load() || !audioOutputListed(state.audioOutput.devices, id) {
		return false
	}
	return p.set("audio-device", id, "Audio output")
}
