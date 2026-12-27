//go:build !linux || (!amd64 && !arm64)

package main

func openAdvancedPlayback(path string, remote bool, hardware string) (playbackPlayer, error) {
	return nil, errAdvancedUnavailable
}
func advancedPlaybackAvailable() bool { return false }
