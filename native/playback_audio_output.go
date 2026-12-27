package main

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Output selection is optional and playback-session scoped. In particular,
// a requested output ID is not proof of a physical speaker being active:
// libmpv's audio-device property represents the requested route.
type audioOutputDevice struct{ ID, Name string }
type audioOutputSnapshot struct {
	devices           []audioOutputDevice
	requested, driver string
}
type audioOutputControls interface {
	AudioOutputs() []audioOutputDevice
	RequestedAudioOutput() string
	AudioOutputDriver() string
	SelectAudioOutput(string) bool
}

func validAudioOutputID(id string) bool {
	if id == "" || id == "auto" || len(id) > 2048 || !utf8.ValidString(id) {
		return false
	}
	for _, r := range id {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return false
		}
	}
	driver, device, ok := strings.Cut(id, "/")
	if !ok || driver == "" || device == "" {
		return false
	}
	// Test/null and file/encoding renderers are not selectable audio devices.
	switch strings.ToLower(driver) {
	case "null", "pcm", "lavc":
		return false
	case "alsa":
		// ALSA enumeration includes software plugins (resamplers,
		// upmix, JACK bridges) with no physical device at all. Keep
		// only entries identifying an actual card, not generic PCM
		// plugin names. The Default route remains available for
		// custom ALSA setups.
		lower := strings.ToLower(device)
		return strings.HasPrefix(lower, "hw:") || strings.HasPrefix(lower, "plughw:") || strings.Contains(lower, "card=")
	}
	return device != "default" && device != "auto"
}
func audioOutputListed(devices []audioOutputDevice, id string) bool {
	if id == "auto" {
		return true
	}
	if !validAudioOutputID(id) {
		return false
	}
	for _, device := range devices {
		if device.ID == id {
			return true
		}
	}
	return false
}

func (s screen) audioOutputMenu() {
	a := s.app
	player := a.p
	p, ok := player.(audioOutputControls)
	if !ok {
		return
	}
	s.trackRow("output-back", "Back", false, func() { a.popup("Audio & subtitles", "", a.x, a.y) })
	requested := p.RequestedAudioOutput()
	if requested == "" {
		requested = "auto"
	}
	selectOutput := func(id string) {
		// The native menu closure may outlive a replaced player. Never route
		// another video's output from an old menu.
		if a.p != player {
			a.notice = "Playback changed. Open the audio menu again."
			a.opened = false
			return
		}
		if !p.SelectAudioOutput(id) {
			a.notice = "Audio output unavailable. Reopen the menu and choose an available device."
		} else {
			a.notice = ""
			a.backendNotice = ""
		}
		a.opened = false
	}
	s.trackRow("output-default", "Default", requested == "auto", func() { selectOutput("auto") })
	devices := p.AudioOutputs()
	for _, d := range devices {
		device := d
		s.trackRow("output:"+device.ID, device.Name, requested == device.ID, func() { selectOutput(device.ID) })
	}
	if len(devices) == 0 {
		s.txt("No additional audio outputs detected.", 13).TextColor(s.mut).Padding(8)
	}
	if requested != "auto" && !audioOutputListed(devices, requested) {
		s.txt("Selected output is no longer available. Choose Default.", 13).TextColor(s.mut).Padding(8)
	}
}
