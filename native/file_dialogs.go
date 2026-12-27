package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
)

// The picker and library scan share the same extension policy. The explicit
// All files choice is still available for unusual capitalization; selecting a
// file does not bypass the normal validation.
var videoExtensions = []string{"mp4", "mkv", "webm", "avi", "mov", "m4v", "ts", "ogv", "mpg", "mpeg", "m2ts", "mts", "vob", "3gp", "3g2", "flv", "wmv", "asf", "mxf", "divx"}
var externalAudioExtensions = []string{"wav", "mp3", "flac", "aac", "m4a", "ogg", "opus", "ac3", "eac3", "dts", "ape", "aiff", "aif", "mka", "mkv", "webm", "mp4", "mov", "wma"}

func hasMediaExtension(path string, extensions []string) bool {
	return slices.Contains(extensions, strings.ToLower(strings.TrimPrefix(filepath.Ext(path), ".")))
}

func mediaDialogFilters(name string, extensions []string) []mygo.FileFilter {
	// Some Linux native pickers use case-sensitive glob patterns.
	cases := make([]string, 0, len(extensions)*2)
	for _, ext := range extensions {
		cases = append(cases, ext, strings.ToUpper(ext))
	}
	return []mygo.FileFilter{{Name: name, Extensions: cases}, {Name: "All files", Extensions: []string{"*"}}}
}

func existingDialogDirectory(path string) string {
	if !filepath.IsAbs(path) {
		return ""
	}
	st, err := os.Stat(path)
	if err != nil {
		return ""
	}
	if st.IsDir() {
		return filepath.Clean(path)
	}
	if st.Mode().IsRegular() {
		return filepath.Dir(path)
	}
	return ""
}

// Prefer the actual local video or current folder, then the selected title,
// then a recent available configured source. Stream addresses and missing
// volumes must never become native dialog defaults.
func (a *app) mediaDialogDirectory() string {
	for _, path := range []string{a.now, a.folder, a.chosen} {
		if filepath.IsAbs(path) && a.libraryPathUnavailable(path) {
			continue
		}
		if dir := existingDialogDirectory(path); dir != "" {
			return dir
		}
	}
	for _, source := range [][]string{a.Roots, a.Files} {
		for i := len(source) - 1; i >= max(0, len(source)-16); i-- {
			if filepath.IsAbs(source[i]) && a.libraryPathUnavailable(source[i]) {
				continue
			}
			if dir := existingDialogDirectory(source[i]); dir != "" {
				return dir
			}
		}
	}
	return ""
}

func (a *app) videoDialogOptions(title string, folder bool) mygo.OpenDialogOptions {
	opts := mygo.OpenDialogOptions{
		Parent: a.win, Title: title, DefaultPath: a.mediaDialogDirectory(),
		Directory: folder, Multiple: !folder,
	}
	if !folder {
		opts.Filters = mediaDialogFilters("Video files", videoExtensions)
	}
	return opts
}

func (a *app) subtitleDialogOptions() mygo.OpenDialogOptions {
	extensions := []string{"srt", "vtt"}
	if a.advanced() != nil {
		extensions = append(extensions, "ass", "ssa")
	}
	return mygo.OpenDialogOptions{
		Parent: a.win, Title: "Choose subtitle file", DefaultPath: a.mediaDialogDirectory(),
		Filters: mediaDialogFilters("Subtitle files", extensions),
	}
}

func (a *app) audioDialogOptions() mygo.OpenDialogOptions {
	extensions := externalAudioExtensions
	if a.advanced() == nil {
		extensions = []string{"wav", "mp3", "flac", "aac", "m4a", "ogg", "opus", "ac3", "ape", "aiff", "aif", "mka", "mkv", "webm", "mp4", "mov"}
	}
	return mygo.OpenDialogOptions{
		Parent: a.win, Title: "Choose custom audio", DefaultPath: a.mediaDialogDirectory(),
		Filters: mediaDialogFilters("Audio files", extensions),
	}
}

// Native picker filters are a hint, not validation. Preserve a deliberate
// re-selection of an existing source as a refresh; reject cross-kind and
// unavailable selections before changing the library.
func (a *app) libraryDialogPaths(paths []string, folder bool) []string {
	valid := make([]string, 0, len(paths))
	for _, path := range paths {
		p, err := filepath.Abs(path)
		if err != nil {
			continue
		}
		info, err := os.Stat(p)
		if err != nil {
			continue
		}
		if folder && info.IsDir() || !folder && info.Mode().IsRegular() && videoFile(p) {
			valid = append(valid, p)
		}
	}
	return valid
}
