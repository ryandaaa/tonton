package main

import "testing"

func TestAudioOutputPolicy(t *testing.T) {
	for _, id := range []string{"auto", "", "alsa", "alsa/default", "alsa/lavrate", "alsa/samplerate", "alsa/upmix", "alsa/jack", "null/device", "pcm/file", "lavc/file", "pulse/default", "pulse/auto", "pulse/invalid\nname", "pipewire/"} {
		if validAudioOutputID(id) {
			t.Fatalf("accepted generic/non-output %q", id)
		}
	}
	for _, id := range []string{"pulse/alsa_output.pci-0000_00_1f.3.analog-stereo", "pulse/virtual_output", "pipewire/42", "alsa/hw:CARD=PCH,DEV=0", "alsa/plughw:1,0", "alsa/hdmi:CARD=HDMI,DEV=1"} {
		if !validAudioOutputID(id) {
			t.Fatalf("rejected discovered output %q", id)
		}
	}
	devices := []audioOutputDevice{{ID: "pulse/output_a", Name: "Output A"}}
	if !audioOutputListed(devices, "auto") || !audioOutputListed(devices, "pulse/output_a") || audioOutputListed(devices, "pulse/output_b") || audioOutputListed(devices, "null/device") {
		t.Fatal("selection was not exact-listed")
	}
}
