package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"strings"
	"unicode/utf8"
)

const (
	statePrimary          = "library.json"
	statePrevious         = "library.previous.json"
	stateLockFile         = "library.lock"
	stateSchemaVersion    = 1
	maxStateBytes         = 32 << 20
	maxStateEntries       = 200000
	maxStatePathBytes     = 16384
	maxStatePlaylistNames = 4096
	maxStateRoots         = 4096
)

type stateGeneration struct {
	value state
	raw   []byte
	hash  [32]byte
	info  os.FileInfo
	kind  string // missing, valid, corrupt, future, unsafe
}
type stateFingerprint struct {
	hash [32]byte
	info os.FileInfo
	kind string
}

func (g stateGeneration) fingerprint() stateFingerprint {
	return stateFingerprint{g.hash, g.info, g.kind}
}
func (f stateFingerprint) same(g stateGeneration) bool {
	if f.kind != g.kind {
		return false
	}
	if f.kind == "missing" {
		return true
	}
	return f.info != nil && g.info != nil && os.SameFile(f.info, g.info) && f.info.Size() == g.info.Size() && f.info.ModTime().Equal(g.info.ModTime()) && f.hash == g.hash
}

type stateStore struct {
	dirInfo           os.FileInfo
	primary, previous stateFingerprint
	blocked           bool
	warning           string
	// A successful quarantine copy can be reused after a later failed write;
	// each reuse is checked against exact bytes and file identity first.
	quarantinePrimary, quarantinePrevious string
}

func defaultState() state {
	return state{Version: stateSchemaVersion, Volume: .75, Rate: 1, Lists: map[string][]string{}, Pos: map[string]float64{}, When: map[string]int64{}, Watched: map[string]bool{}}
}
func statePathOK(s string) bool {
	return s != "" && len(s) <= maxStatePathBytes && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}
func stateNameOK(s string) bool {
	return strings.TrimSpace(s) != "" && len(s) <= maxStatePathBytes && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}
func stateFinite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// Bound the allocation of json.Marshal before it runs. Individual path
// limits alone would still allow billions of bytes across a large map.
// Account for escaping, delimiters and numeric values conservatively.
func stateStringBudget(s string) int64 {
	n := int64(len(s) + 4)
	for _, r := range s {
		switch r {
		case '"', '\\', '\b', '\f', '\n', '\r', '\t':
			n++
		case '<', '>', '&':
			n += 5
		case '\u2028', '\u2029':
			n += 3
		default:
			if r < 0x20 {
				n += 5
			}
		}
	}
	return n
}

// Legacy missing/zero fields use existing application defaults. Malformed
// nonempty enum values or impossible numeric state are not silently reset.
func normalizeState(s state) (state, error) {
	if s.Version != 0 && s.Version != stateSchemaVersion {
		return state{}, errStateFuture
	}
	s.Version = stateSchemaVersion
	if s.Lists == nil {
		s.Lists = map[string][]string{}
	}
	if s.Pos == nil {
		s.Pos = map[string]float64{}
	}
	if s.When == nil {
		s.When = map[string]int64{}
	}
	if s.Watched == nil {
		s.Watched = map[string]bool{}
	}
	if s.ThemeMode == "" {
		s.ThemeMode = "Dark"
		if s.Light {
			s.ThemeMode = "Light"
		}
	}
	if s.ThemeMode != "System" && s.ThemeMode != "Light" && s.ThemeMode != "Dark" {
		return state{}, errStateFuture
	}
	if s.ThemeMode == "Light" {
		s.Light = true
	} else if s.ThemeMode == "Dark" {
		s.Light = false
	}
	if s.PlaybackBackend == "" {
		s.PlaybackBackend = "System"
	}
	if s.PlaybackBackend != "System" && s.PlaybackBackend != "Advanced" {
		return state{}, errStateFuture
	}
	if s.HardwareDecode == "" {
		s.HardwareDecode = "Auto"
	}
	if s.HardwareDecode != "Auto" && s.HardwareDecode != "Off" {
		return state{}, errStateFuture
	}
	if s.RenderQuality < videoQualityAuto || s.RenderQuality > videoQualityFull {
		return state{}, errStateFuture
	}
	if !stateFinite(float64(s.Zoom)) || s.Zoom != 0 && (s.Zoom < .75 || s.Zoom > 2) {
		return state{}, errors.New("invalid zoom")
	}
	// Optional panel preferences; older profiles omit them. Keep valid
	// library data even when a display preference is out of range.
	s.SidebarWidth = panelPreference(s.SidebarWidth, sidebarMin, sidebarMax)
	s.DetailsWidth = panelPreference(s.DetailsWidth, detailsMin, detailsMax)
	if !stateFinite(s.Volume) || s.Volume < 0 || s.Volume > 1 {
		return state{}, errors.New("invalid volume")
	}
	// Actual older app defaults to 1; null/missing JSON retains that default.
	if !stateFinite(s.Rate) || s.Rate < .25 || s.Rate > 4 {
		return state{}, errors.New("invalid playback rate")
	}
	style := s.SubStyle
	normalized := normalizedSubtitleAppearance(style)
	if style.Size != 0 && style.Size != normalized.Size || style.Position != 0 && style.Position != normalized.Position {
		return state{}, errors.New("invalid subtitle size or position")
	}
	if style.Color != "" && style.Color != normalized.Color || style.Background != "" && style.Background != normalized.Background || style.Encoding != "" && style.Encoding != normalized.Encoding {
		return state{}, errStateFuture
	}
	s.SubStyle = normalized
	if len(s.Roots) > maxStateRoots || len(s.Names) > maxStatePlaylistNames || len(s.Lists) > maxStatePlaylistNames {
		return state{}, errors.New("state collection limit")
	}
	total := 0
	budget := int64(4096) // fixed fields and object syntax
	charge := func(v string, extra int64) bool {
		budget += stateStringBudget(v) + extra
		return budget <= maxStateBytes
	}
	for _, items := range [][]string{s.Roots, s.Files, s.Saved, s.Recent} {
		if len(items) > maxStateEntries || total > maxStateEntries-len(items) {
			return state{}, errors.New("state item limit")
		}
		total += len(items)
		for _, path := range items {
			if !statePathOK(path) || !charge(path, 0) {
				return state{}, errors.New("invalid or oversized state path")
			}
		}
	}
	for _, name := range s.Names {
		if !stateNameOK(name) || !charge(name, 0) {
			return state{}, errors.New("invalid or oversized playlist name")
		}
	}
	for name, items := range s.Lists {
		if !stateNameOK(name) || !charge(name, 8) || len(items) > maxStateEntries || total > maxStateEntries-len(items) {
			return state{}, errors.New("invalid playlist")
		}
		total += len(items)
		for _, path := range items {
			if !statePathOK(path) || !charge(path, 0) {
				return state{}, errors.New("invalid or oversized playlist path")
			}
		}
	}
	if len(s.Pos) > maxStateEntries || len(s.When) > maxStateEntries || len(s.Watched) > maxStateEntries {
		return state{}, errors.New("state history limit")
	}
	for path, pos := range s.Pos {
		if !statePathOK(path) || !charge(path, 32) || !stateFinite(pos) || pos < 0 || pos > 365*24*3600 {
			return state{}, errors.New("invalid resume position")
		}
	}
	for path, when := range s.When {
		if !statePathOK(path) || !charge(path, 32) || when < 0 || when > 253402300799 {
			return state{}, errors.New("invalid history timestamp")
		}
	}
	for path := range s.Watched {
		if !statePathOK(path) || !charge(path, 12) {
			return state{}, errors.New("invalid watched path")
		}
	}
	return s, nil
}

var errStateFuture = errors.New("state version or field is unsupported")

// encoding/json otherwise accepts duplicate keys (including differently
// capitalized struct keys), and silently does last-value-wins. Paths in
// maps remain case-sensitive because local files can differ by case.
func stateJSONValue(d *json.Decoder, depth int, structKeys bool, tokens *int) error {
	if depth > 40 || *tokens > 2_000_000 {
		return errors.New("state JSON limit")
	}
	token, e := d.Token()
	if e != nil {
		return e
	}
	*tokens++
	switch token {
	case json.Delim('{'):
		seen := map[string]bool{}
		for d.More() {
			k, e := d.Token()
			if e != nil {
				return e
			}
			*tokens++
			name, ok := k.(string)
			if !ok {
				return errors.New("invalid state key")
			}
			compare := name
			if structKeys {
				compare = strings.ToLower(compare)
			}
			if seen[compare] {
				return errors.New("duplicate state key")
			}
			seen[compare] = true
			nestedStruct := depth == 0 && strings.EqualFold(name, "SubStyle")
			if e = stateJSONValue(d, depth+1, nestedStruct, tokens); e != nil {
				return e
			}
		}
		_, e = d.Token()
	case json.Delim('['):
		for d.More() {
			if e = stateJSONValue(d, depth+1, false, tokens); e != nil {
				return e
			}
		}
		_, e = d.Token()
	}
	return e
}
func decodeState(data []byte) (state, error) {
	trim := bytes.TrimSpace(data)
	if len(data) > maxStateBytes || len(trim) == 0 || trim[0] != '{' || !utf8.Valid(data) {
		return state{}, errors.New("invalid state JSON")
	}
	d := json.NewDecoder(bytes.NewReader(trim))
	d.UseNumber()
	n := 0
	if e := stateJSONValue(d, 0, true, &n); e != nil {
		return state{}, e
	}
	if _, e := d.Token(); !errors.Is(e, io.EOF) {
		return state{}, errors.New("trailing state JSON")
	}
	value := defaultState()
	d = json.NewDecoder(bytes.NewReader(trim))
	d.DisallowUnknownFields()
	if e := d.Decode(&value); e != nil {
		if strings.HasPrefix(e.Error(), "json: unknown field ") {
			return state{}, errStateFuture
		}
		return state{}, e
	}
	return normalizeState(value)
}
func encodeState(value state) ([]byte, error) {
	value, e := normalizeState(value)
	if e != nil {
		return nil, e
	}
	data, e := json.Marshal(value)
	if e != nil || len(data) > maxStateBytes {
		return nil, errors.New("library state exceeds its safe size limit")
	}
	return data, nil
}

func sameStateFile(a, b os.FileInfo) bool {
	return a != nil && b != nil && a.Mode().IsRegular() && b.Mode().IsRegular() && os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}
func readStateGeneration(root *os.Root, name string) stateGeneration {
	return readStateGenerationKnown(root, name)
}

// Saves compare exact-byte fingerprints. A previously validated hash
// avoids repeatedly decoding the same large playlist/history generation.
func readStateGenerationKnown(root *os.Root, name string, known ...stateFingerprint) stateGeneration {
	before, e := root.Lstat(name)
	if errors.Is(e, os.ErrNotExist) {
		return stateGeneration{kind: "missing"}
	}
	if e != nil || !before.Mode().IsRegular() {
		return stateGeneration{kind: "unsafe"}
	}
	if before.Size() > maxStateBytes || before.Size() < 0 {
		return stateGeneration{kind: "unsafe"}
	}
	f, e := root.OpenFile(name, stateReadFlags(), 0)
	if e != nil {
		return stateGeneration{kind: "unsafe"}
	}
	defer f.Close()
	actual, e := f.Stat()
	if e != nil || !sameStateFile(before, actual) {
		return stateGeneration{kind: "unsafe"}
	}
	data, e := io.ReadAll(io.LimitReader(f, maxStateBytes+1))
	if e != nil || len(data) > maxStateBytes {
		return stateGeneration{kind: "unsafe"}
	}
	after, e := f.Stat()
	if e != nil || !sameStateFile(actual, after) || int64(len(data)) != after.Size() {
		return stateGeneration{kind: "unsafe"}
	}
	final, e := root.Lstat(name)
	if e != nil || !sameStateFile(after, final) {
		return stateGeneration{kind: "unsafe"}
	}
	g := stateGeneration{kind: "valid", raw: data, hash: sha256.Sum256(data), info: after}
	for _, prior := range known {
		if (prior.kind == "valid" || prior.kind == "corrupt" || prior.kind == "future") && g.hash == prior.hash {
			g.kind = prior.kind
			return g
		}
	}
	g.value, e = decodeState(data)
	if errors.Is(e, errStateFuture) {
		g.kind = "future"
	} else if e != nil {
		g.kind = "corrupt"
	}
	return g
}
func openStateRoot(dir string) (*os.Root, os.FileInfo, error) {
	info, e := os.Lstat(dir)
	if e != nil {
		return nil, nil, e
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, nil, errors.New("unsafe library directory")
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		return nil, nil, e
	}
	now, e := root.Stat(".")
	if e != nil || !now.IsDir() || !os.SameFile(info, now) {
		root.Close()
		return nil, nil, errors.New("library directory changed")
	}
	return root, now, nil
}
func (s *stateStore) block(message string) error {
	s.blocked = true
	s.warning = message
	return errors.New(message)
}
func loadStateStore(dir string) (state, stateStore) {
	defaults, _ := normalizeState(defaultState())
	store := stateStore{primary: stateFingerprint{kind: "missing"}, previous: stateFingerprint{kind: "missing"}}
	if dir == "" {
		return defaults, store
	}
	root, info, e := openStateRoot(dir)
	if errors.Is(e, os.ErrNotExist) {
		return defaults, store
	}
	if e != nil {
		_ = store.block("Library settings folder is unsafe or unavailable. Settings will not be saved. Check its permissions and restart Tonton.")
		return defaults, store
	}
	defer root.Close()
	store.dirInfo = info
	primary, previous := readStateGeneration(root, statePrimary), readStateGeneration(root, statePrevious)
	store.primary, store.previous = primary.fingerprint(), previous.fingerprint()
	if primary.kind == "valid" {
		if previous.kind == "future" || previous.kind == "unsafe" {
			_ = store.block("The previous library settings file is newer or unsafe. Your original files are retained. Check the backup and restart Tonton.")
		}
		if previous.kind == "corrupt" {
			store.warning = "The previous settings copy is damaged. It will be preserved before a replacement is saved."
		}
		return primary.value, store
	}
	if primary.kind == "missing" && previous.kind == "missing" {
		return defaults, store
	}
	if previous.kind == "valid" {
		switch primary.kind {
		case "missing":
			store.warning = "Recovered library settings from the previous copy."
		case "corrupt":
			store.warning = "Recovered previous library settings. The damaged original will be preserved before saving."
		default:
			_ = store.block("Recovered previous library settings. The newer or unsafe original is retained; saving is disabled until it is resolved and Tonton is restarted.")
		}
		return previous.value, store
	}
	_ = store.block("Library settings could not be recovered. Original files are retained; saving is disabled. Restore a valid library.json and restart Tonton.")
	return defaults, store
}

// Persistent lock file: never unlink it, since doing so would let another
// process acquire a different inode while an existing process owns the lock.
func acquireStateLock(root *os.Root) (*os.File, error) {
	before, e := root.Lstat(stateLockFile)
	var f *os.File
	if errors.Is(e, os.ErrNotExist) {
		f, e = root.OpenFile(stateLockFile, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
		if errors.Is(e, os.ErrExist) {
			return nil, errors.New("Library settings are busy. Try saving again.")
		}
	} else if e == nil && before.Mode().IsRegular() {
		f, e = root.OpenFile(stateLockFile, stateReadFlags()|os.O_RDWR, 0)
	} else {
		return nil, errors.New("Library settings lock is unsafe. Restart after checking the settings folder.")
	}
	if e != nil {
		return nil, errors.New("Cannot lock library settings. Check the settings folder.")
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
		}
	}()
	actual, e := f.Stat()
	if e != nil || !actual.Mode().IsRegular() {
		return nil, errors.New("Library settings lock is unsafe.")
	}
	after, e := root.Lstat(stateLockFile)
	if e != nil || !after.Mode().IsRegular() || !os.SameFile(actual, after) || (before != nil && !os.SameFile(before, actual)) {
		return nil, errors.New("Library settings lock changed.")
	}
	if e = lockStateFile(f); e != nil {
		return nil, e
	}
	// Recheck after acquiring the lock; all cooperating processes use the
	// same file and compare both generations before writing.
	after, e = root.Lstat(stateLockFile)
	if e != nil || !after.Mode().IsRegular() || !os.SameFile(actual, after) {
		return nil, errors.New("Library settings lock changed.")
	}
	ok = true
	return f, nil
}

// Create a random exclusive file inside the opened directory, never the
// predictable legacy library.json.tmp. File bytes are fsynced before rename.
func writeExclusiveState(root *os.Root, prefix string, data []byte) (string, error) {
	var nonce [16]byte
	if _, e := rand.Read(nonce[:]); e != nil {
		return "", e
	}
	name := prefix + hex.EncodeToString(nonce[:])
	f, e := root.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return "", e
	}
	initial, e := f.Stat()
	if e != nil {
		f.Close()
		return "", e
	}
	verified := false
	defer func() {
		f.Close()
		if !verified {
			if now, e := root.Lstat(name); e == nil && now.Mode().IsRegular() && os.SameFile(initial, now) {
				_ = root.Remove(name)
			}
		}
	}()
	if n, e := f.Write(data); e != nil || n != len(data) {
		return "", errors.New("could not write complete library state")
	}
	if e = f.Sync(); e != nil {
		return "", e
	}
	if e = f.Close(); e != nil {
		return "", e
	}
	// Hash exact contents and recheck identity after creation.
	g := readStateGeneration(root, name)
	if g.info == nil || !os.SameFile(g.info, initial) || g.hash != sha256.Sum256(data) {
		return "", errors.New("temporary library state verification failed")
	}
	verified = true
	return name, nil
}
func preserveStateCorrupt(root *os.Root, name string, g stateGeneration, prior string) (string, error) {
	if g.kind != "corrupt" || g.info == nil {
		return "", errors.New("cannot preserve unverified state")
	}
	if prior != "" {
		old := readStateGenerationKnown(root, prior, g.fingerprint())
		if old.kind == "corrupt" && old.hash == g.hash && syncStateDirectory(root) == nil {
			return prior, nil
		}
	}
	copy, e := writeExclusiveState(root, name+".corrupt-", g.raw)
	if e != nil {
		return "", e
	}
	if e = syncStateDirectory(root); e != nil {
		return "", e
	}
	return copy, nil
}

// Replace only after rechecking both exact bytes and underlying file
// identity. Return the new generation even if a directory fsync fails, so
// retries do not mistake our own completed rename for an external writer.
func replaceStateGeneration(root *os.Root, name string, data []byte, expected stateFingerprint) (stateGeneration, error) {
	tmp, e := writeExclusiveState(root, ".library-write-", data)
	if e != nil {
		return stateGeneration{}, e
	}
	temp := readStateGeneration(root, tmp)
	defer func() {
		if now, e := root.Lstat(tmp); e == nil && temp.info != nil && now.Mode().IsRegular() && os.SameFile(temp.info, now) {
			_ = root.Remove(tmp)
		}
	}()
	if temp.kind != "valid" {
		return stateGeneration{}, errors.New("library write did not validate")
	}
	if !expected.same(readStateGenerationKnown(root, name, expected)) {
		return stateGeneration{}, errStateChanged
	}
	if e = root.Rename(tmp, name); e != nil {
		return stateGeneration{}, e
	}
	g := readStateGenerationKnown(root, name, temp.fingerprint())
	if g.kind != "valid" || g.hash != sha256.Sum256(data) {
		return stateGeneration{}, errStateChanged
	}
	if e = syncStateDirectory(root); e != nil {
		return g, e
	}
	return g, nil
}

var errStateChanged = errors.New("library state changed")

func (s *stateStore) conflict() error {
	return s.block("Library settings changed in another process. This session will not overwrite them. Restart Tonton to reload the latest settings.")
}
func (s *stateStore) save(dir string, value state) error {
	if dir == "" {
		return nil
	}
	if s.blocked {
		return errors.New(s.warning)
	}
	data, e := encodeState(value)
	if e != nil {
		return errors.New("Invalid or oversized library settings were not saved. Existing files are unchanged.")
	}
	// Only create a missing application directory if it was missing when
	// loaded. Never replace a disappeared directory or follow a symlink.
	if s.dirInfo == nil {
		if e = os.MkdirAll(dir, 0700); e != nil {
			return errors.New("Cannot create the library settings folder.")
		}
	}
	root, info, e := openStateRoot(dir)
	if e != nil {
		return errors.New("Cannot access safe library settings storage.")
	}
	defer root.Close()
	if s.dirInfo != nil && !os.SameFile(s.dirInfo, info) {
		return s.conflict()
	}
	s.dirInfo = info
	lock, e := acquireStateLock(root)
	if e != nil {
		return e
	}
	defer lock.Close()
	primary, previous := readStateGenerationKnown(root, statePrimary, s.primary), readStateGenerationKnown(root, statePrevious, s.previous)
	if !s.primary.same(primary) || !s.previous.same(previous) {
		return s.conflict()
	}
	// A routine playback tick or final save with identical bytes must
	// not rotate away the genuinely previous generation. Repair a missing
	// or damaged backup below even when the primary itself is unchanged.
	if primary.kind == "valid" && primary.hash == sha256.Sum256(data) && previous.kind == "valid" {
		if now, e := os.Lstat(dir); e != nil || !now.IsDir() || !os.SameFile(info, now) {
			return s.conflict()
		}
		return nil
	}
	// A corrupt generation must be preserved before it may be replaced.
	if primary.kind == "corrupt" {
		s.quarantinePrimary, e = preserveStateCorrupt(root, statePrimary, primary, s.quarantinePrimary)
		if e != nil {
			return errors.New("Cannot preserve damaged library settings. Original files are unchanged.")
		}
	}
	if previous.kind == "corrupt" {
		s.quarantinePrevious, e = preserveStateCorrupt(root, statePrevious, previous, s.quarantinePrevious)
		if e != nil {
			return errors.New("Cannot preserve damaged backup. Original files are unchanged.")
		}
	}
	// Retain the last valid primary, or the existing recovery backup when
	// primary is missing/damaged. A fresh install gets a verified backup too.
	backup := data
	if primary.kind == "valid" {
		backup = primary.raw
	} else if previous.kind == "valid" {
		backup = previous.raw
	}
	if previous.kind != "valid" || previous.hash != sha256.Sum256(backup) {
		g, e := replaceStateGeneration(root, statePrevious, backup, s.previous)
		if g.kind == "valid" {
			s.previous = g.fingerprint()
		}
		if errors.Is(e, errStateChanged) {
			return s.conflict()
		}
		if e != nil {
			return errors.New("Could not save the verified library backup. Original library settings are unchanged.")
		}
	}
	// Another process honoring our lock cannot change either generation.
	// Detect ordinary external edits immediately before the primary rename.
	if !s.previous.same(readStateGenerationKnown(root, statePrevious, s.previous)) {
		return s.conflict()
	}
	if primary.kind != "valid" || primary.hash != sha256.Sum256(data) {
		g, e := replaceStateGeneration(root, statePrimary, data, s.primary)
		if g.kind == "valid" {
			s.primary = g.fingerprint()
		}
		if errors.Is(e, errStateChanged) {
			return s.conflict()
		}
		if e != nil {
			return errors.New("Could not save library settings durably. The verified backup is retained.")
		}
	}
	if now, e := os.Lstat(dir); e != nil || !now.IsDir() || !os.SameFile(info, now) {
		return s.conflict()
	}
	if s.quarantinePrimary != "" || s.quarantinePrevious != "" {
		s.warning = "Recovered library settings. Damaged copies are preserved in the settings folder."
	}
	return nil
}
