package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	libraryIndexVersion        = 2
	maxLibraryIndexBytes int64 = 64 << 20
	maxLibraryItems            = 100000
	maxLibraryRoots            = 64
	maxLibraryText             = 32 << 10
)

const libraryIndexReadWarning = "The library index could not be read. A new scan will rebuild it."

type fileStamp struct {
	Size, Modified int64
	Mode           uint32
	Physical       string
}

type videoSignature struct {
	Media       fileStamp
	Poster      string
	PosterStamp fileStamp
}

type libraryIndex struct {
	Version    int
	Items      map[string]film
	Paths      []string
	Signatures map[string]videoSignature
	Roots      map[string]libraryRootRecord
}

// Snapshots are immutable once published. The UI owns a separate items map
// because playback can add a temporary stream entry under the empty key.
func emptyLibraryIndex() libraryIndex {
	return libraryIndex{Version: libraryIndexVersion, Items: map[string]film{}, Signatures: map[string]videoSignature{}, Roots: map[string]libraryRootRecord{}}
}

func cleanLibraryPath(path string) string {
	if path == "" || len(path) > maxLibraryText || !utf8.ValidString(path) || strings.ContainsRune(path, 0) {
		return ""
	}
	p, e := filepath.Abs(path)
	if e != nil {
		return ""
	}
	return filepath.Clean(p)
}
func pathMapKey(path string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

type librarySources struct {
	roots, files []string
	fileSet      map[string]bool
}

func newLibrarySources(roots, files []string) librarySources {
	norm := func(paths []string) []string {
		var out []string
		seen := map[string]bool{}
		for _, p := range paths {
			if p = cleanLibraryPath(p); p != "" && !seen[pathMapKey(p)] {
				seen[pathMapKey(p)] = true
				out = append(out, p)
			}
		}
		return out
	}
	s := librarySources{roots: norm(roots), files: norm(files), fileSet: map[string]bool{}}
	for _, p := range s.files {
		s.fileSet[pathMapKey(p)] = true
	}
	return s
}
func (s librarySources) equal(other librarySources) bool {
	return slices.Equal(s.roots, other.roots) && slices.Equal(s.files, other.files)
}
func (s librarySources) contains(path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	if s.fileSet[pathMapKey(path)] {
		return true
	}
	for _, root := range s.roots {
		if pathWithinRoot(root, path) {
			return true
		}
	}
	return false
}
func withinSource(path string, roots, files []string) bool {
	return newLibrarySources(roots, files).contains(path)
}
func videoFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".mkv", ".webm", ".avi", ".mov", ".m4v", ".ts", ".ogv", ".mpg", ".mpeg", ".m2ts", ".mts", ".vob", ".3gp", ".3g2", ".flv", ".wmv", ".asf", ".mxf", ".divx":
		return true
	}
	return false
}
func validIndexKey(path string) bool {
	return filepath.IsAbs(path) && cleanLibraryPath(path) == path && videoFile(path)
}
func validIndexFilm(f film) bool {
	if math.IsNaN(f.Seconds) || math.IsInf(f.Seconds, 0) || f.Seconds < 0 {
		return false
	}
	for _, s := range []string{f.Name, f.Ep, f.Art} {
		if len(s) > maxLibraryText || !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
			return false
		}
	}
	return true
}
func cacheArtPath(dir, art string) bool {
	if dir == "" || !filepath.IsAbs(art) || cleanLibraryPath(art) != art {
		return false
	}
	base := filepath.Base(art)
	if len(base) != 68 || !strings.HasSuffix(base, ".jpg") || strings.Trim(base[:64], "0123456789abcdef") != "" {
		return false
	}
	return sourcePathEqual(filepath.Dir(art), filepath.Join(dir, "art"))
}
func allowedFilmArt(dir, key, art string) bool {
	if art == "" {
		return true
	}
	if cacheArtPath(dir, art) {
		return true
	}
	base := strings.TrimSuffix(key, filepath.Ext(key))
	return sourcePathEqual(art, base+".jpg") || sourcePathEqual(art, base+".png")
}
func validFileStamp(s fileStamp) bool {
	return s.Size >= 0 && len(s.Physical) <= 200 && os.FileMode(s.Mode).IsRegular()
}
func validVideoSignature(key string, s videoSignature) bool {
	if !validFileStamp(s.Media) {
		return false
	}
	if s.Poster == "" {
		return s.PosterStamp == (fileStamp{})
	}
	base := strings.TrimSuffix(key, filepath.Ext(key))
	return (sourcePathEqual(s.Poster, base+".jpg") || sourcePathEqual(s.Poster, base+".png")) && validFileStamp(s.PosterStamp)
}

// Filter sources in O(items + roots*items), with O(1) explicit-file
// membership. Never keep a cache record from a removed source. Metadata is
// kept without touching the video on cold startup, including offline rows.
func filterLibraryIndex(index libraryIndex, sources librarySources, dir string) libraryIndex {
	out := emptyLibraryIndex()
	seen := make(map[string]bool, len(index.Paths))
	for _, key := range index.Paths {
		f, ok := index.Items[key]
		if !ok || seen[pathMapKey(key)] || !validIndexKey(key) || !sources.contains(key) || !validIndexFilm(f) {
			continue
		}
		seen[pathMapKey(key)] = true
		if !allowedFilmArt(dir, key, f.Art) {
			f.Art = ""
		}
		out.Paths = append(out.Paths, key)
		out.Items[key] = f
		if s, ok := index.Signatures[key]; ok && validVideoSignature(key, s) {
			out.Signatures[key] = s
		}
	}
	for _, root := range sources.roots {
		if v, ok := index.Roots[root]; ok && filepath.IsAbs(v.Resolved) && cleanLibraryPath(v.Resolved) == v.Resolved && len(v.Physical) <= 200 {
			out.Roots[root] = v
		}
	}
	return out
}

// The v2 disk format stores each ordered path once, alongside its film
// metadata and optional signature. Decode/encode records individually so
// the count and byte limits are enforced before a giant map allocation.
type libraryIndexRecord struct {
	Path      string
	Film      film
	Signature *videoSignature `json:",omitempty"`
}
type libraryIndexDisk struct {
	Version                      int
	Items, Paths, Entries, Roots json.RawMessage
}

func decodeIndexMap[T any](raw json.RawMessage, limit int) (map[string]T, error) {
	out := map[string]T{}
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return out, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, e := dec.Token(); e != nil || tok != json.Delim('{') {
		return nil, errors.New("invalid library index map")
	}
	for dec.More() {
		if len(out) >= limit {
			return nil, errors.New("library index exceeds record limit")
		}
		tok, e := dec.Token()
		key, ok := tok.(string)
		if e != nil || !ok || len(key) > maxLibraryText {
			return nil, errors.New("invalid library index key")
		}
		if _, exists := out[key]; exists {
			return nil, errors.New("duplicate library index key")
		}
		var value T
		if e = dec.Decode(&value); e != nil {
			return nil, e
		}
		out[key] = value
	}
	if tok, e := dec.Token(); e != nil || tok != json.Delim('}') {
		return nil, errors.New("invalid library index map")
	}
	return out, nil
}
func decodeIndexArray[T any](raw json.RawMessage, limit int, visit func(T) error) error {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, e := dec.Token(); e != nil || tok != json.Delim('[') {
		return errors.New("invalid library index list")
	}
	n := 0
	for dec.More() {
		n++
		if n > limit {
			return errors.New("library index exceeds record limit")
		}
		var value T
		if e := dec.Decode(&value); e != nil {
			return e
		}
		if e := visit(value); e != nil {
			return e
		}
	}
	if tok, e := dec.Token(); e != nil || tok != json.Delim(']') {
		return errors.New("invalid library index list")
	}
	return nil
}
func decodeLibraryIndex(b []byte, sources librarySources, dir string) (libraryIndex, error) {
	out := emptyLibraryIndex()
	// RawMessage copies only the bounded top-level fields; maps and
	// records are then streamed with limits rather than allocated from
	// arbitrary element counts in the cache.
	var disk libraryIndexDisk
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if e := dec.Decode(&disk); e != nil {
		return out, e
	}
	if _, e := dec.Token(); e != io.EOF {
		return out, errors.New("invalid trailing library index data")
	}
	switch disk.Version {
	case 1:
		items, e := decodeIndexMap[film](disk.Items, maxLibraryItems)
		if e != nil {
			return out, e
		}
		legacy := emptyLibraryIndex()
		legacy.Items = items
		if e = decodeIndexArray[string](disk.Paths, maxLibraryItems, func(path string) error {
			if len(path) > maxLibraryText {
				return errors.New("invalid library index path")
			}
			legacy.Paths = append(legacy.Paths, path)
			return nil
		}); e != nil {
			return out, e
		}
		return filterLibraryIndex(legacy, sources, dir), nil
	case libraryIndexVersion:
		if len(disk.Entries) == 0 || bytes.Equal(disk.Entries, []byte("null")) {
			return out, errors.New("missing library index entries")
		}
		roots, e := decodeIndexMap[libraryRootRecord](disk.Roots, maxLibraryRoots)
		if e != nil {
			return out, e
		}
		for _, key := range sources.roots {
			if root, ok := roots[key]; ok && filepath.IsAbs(root.Resolved) && cleanLibraryPath(root.Resolved) == root.Resolved && len(root.Physical) <= 200 {
				out.Roots[key] = root
			}
		}
		seen := map[string]bool{}
		e = decodeIndexArray[libraryIndexRecord](disk.Entries, maxLibraryItems, func(r libraryIndexRecord) error {
			if !validIndexKey(r.Path) || !validIndexFilm(r.Film) || seen[pathMapKey(r.Path)] {
				return errors.New("invalid or duplicate library index record")
			}
			seen[pathMapKey(r.Path)] = true
			if !sources.contains(r.Path) {
				return nil
			}
			if !allowedFilmArt(dir, r.Path, r.Film.Art) {
				r.Film.Art = ""
			}
			out.Paths = append(out.Paths, r.Path)
			out.Items[r.Path] = r.Film
			if r.Signature != nil && validVideoSignature(r.Path, *r.Signature) {
				out.Signatures[r.Path] = *r.Signature
			}
			return nil
		})
		if e != nil {
			return emptyLibraryIndex(), e
		}
		return out, nil
	default:
		return out, errors.New("unknown library index version")
	}
}
func readIndex(dir string, sources librarySources) (libraryIndex, error) {
	out := emptyLibraryIndex()
	if dir == "" {
		return out, nil
	}
	b, e := readLibraryFile(filepath.Join(dir, "index.json"), maxLibraryIndexBytes)
	if os.IsNotExist(e) {
		return out, nil
	}
	if e != nil {
		return out, e
	}
	return decodeLibraryIndex(b, sources, dir)
}

func encodeLibraryIndex(index libraryIndex) ([]byte, error) {
	if len(index.Items) > maxLibraryItems || len(index.Paths) > maxLibraryItems ||
		len(index.Signatures) > maxLibraryItems || len(index.Roots) > maxLibraryRoots {
		return nil, errors.New("library index exceeds record limit")
	}
	var out bytes.Buffer
	appendBytes := func(b []byte) error {
		if int64(len(b)) > maxLibraryIndexBytes-int64(out.Len()) {
			return errLibraryFileTooLarge
		}
		_, e := out.Write(b)
		return e
	}
	if e := appendBytes([]byte(`{"Version":2,"Roots":`)); e != nil {
		return nil, e
	}
	for key, v := range index.Roots {
		if len(key) > maxLibraryText || len(v.Resolved) > maxLibraryText || len(v.Physical) > 200 {
			return nil, errors.New("invalid library root metadata")
		}
	}
	roots, e := json.Marshal(index.Roots)
	if e != nil {
		return nil, e
	}
	if e = appendBytes(roots); e != nil {
		return nil, e
	}
	if e = appendBytes([]byte(`,"Entries":[`)); e != nil {
		return nil, e
	}
	seen := make(map[string]bool, len(index.Paths))
	n := 0
	for _, key := range index.Paths {
		f, ok := index.Items[key]
		if !ok || !validIndexKey(key) || !validIndexFilm(f) || seen[pathMapKey(key)] {
			return nil, errors.New("invalid library index record")
		}
		seen[pathMapKey(key)] = true
		rec := libraryIndexRecord{Path: key, Film: f}
		if sig, ok := index.Signatures[key]; ok && validVideoSignature(key, sig) {
			rec.Signature = &sig
		}
		b, e := json.Marshal(rec)
		if e != nil {
			return nil, e
		}
		if n > 0 {
			if e = appendBytes([]byte(",")); e != nil {
				return nil, e
			}
		}
		if e = appendBytes(b); e != nil {
			return nil, e
		}
		n++
	}
	if e = appendBytes([]byte("] }")); e != nil {
		return nil, e
	}
	return out.Bytes(), nil
}
func writeIndex(dir string, index libraryIndex) error {
	if dir == "" {
		return nil
	}
	b, e := encodeLibraryIndex(index)
	if e != nil {
		return e
	}
	return writeLibraryFile(filepath.Join(dir, "index.json"), b)
}
func (a *app) loadIndex() {
	sources := newLibrarySources(a.Roots, a.Files)
	index, e := readIndex(a.dir, sources)
	if e != nil {
		a.libraryScan.indexNeedsRewrite = true
		if a.notice == "" {
			a.notice = libraryIndexReadWarning
		}
	}
	a.libraryScan.sources = sources
	a.libraryScan.snapshot = index
	a.publishLibraryIndex(index)
}
func (a *app) saveIndex() error {
	// Compatibility for callers/tests writing an explicit UI snapshot.
	// Real scans use the background writer with their immutable index.
	x := a.libraryScan.snapshot
	x.Items = a.items
	x.Paths = a.paths
	return writeIndex(a.dir, filterLibraryIndex(x, newLibrarySources(a.Roots, a.Files), a.dir))
}
