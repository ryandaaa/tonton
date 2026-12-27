package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"tonton/internal/fileguard"
)

const maxLibraryWalkEntries = 500000
const maxPosterBytes int64 = 16 << 20

var errLibraryLimit = errors.New("Library scan reached its safety limit; the previous index was retained.")

type scanCandidate struct {
	key, path string
	root      string
	trust     fileguard.RootRecord
	info      os.FileInfo
	signature videoSignature
}

type libraryScanResult struct {
	index          libraryIndex
	unavailable    []string
	probed, reused int
	changed        bool
	err            error
}

type libraryScanner struct {
	preview           func(libraryIndex, []string)
	inspect           func(context.Context, string, string, string, os.FileInfo) film
	walk              func(string, fs.WalkDirFunc) error
	maxItems, maxWalk int
}

func libraryStamp(info os.FileInfo) fileStamp {
	return fileStamp{Size: info.Size(), Modified: info.ModTime().UnixNano(), Mode: uint32(info.Mode()), Physical: fileguard.PhysicalFileIdentity(info)}
}

func posterCandidate(key, path string) (string, fileStamp) {
	for _, ext := range []string{".jpg", ".png"} {
		actual := strings.TrimSuffix(path, filepath.Ext(path)) + ext
		if st, e := os.Lstat(actual); e == nil && st.Mode().IsRegular() && st.Size() > 0 && st.Size() <= maxPosterBytes {
			return strings.TrimSuffix(key, filepath.Ext(key)) + ext, libraryStamp(st)
		}
	}
	return "", fileStamp{}
}
func candidateFor(key, path string, info os.FileInfo) scanCandidate {
	poster, stamp := posterCandidate(key, path)
	return scanCandidate{key: key, path: path, info: info, signature: videoSignature{Media: libraryStamp(info), Poster: poster, PosterStamp: stamp}}
}

func (c scanCandidate) stillCurrent() bool {
	if c.root != "" && !fileguard.TrustedDescendant(c.root, c.trust, c.key) {
		return false
	}
	info, e := os.Lstat(c.path)
	if e != nil || !info.Mode().IsRegular() || !fileguard.SameFile(c.info, info) {
		return false
	}
	return candidateFor(c.key, c.path, info).signature == c.signature
}

func defaultLibraryScanner() libraryScanner {
	return libraryScanner{inspect: inspectVideoContext, walk: filepath.WalkDir, maxItems: maxLibraryItems, maxWalk: maxLibraryWalkEntries}
}

// Build a private next snapshot on a single scan worker. Errors in one
// source (including nested walk failures or a physical mount replacement)
// retain that source's last complete index, not partial new rows. Other
// healthy sources can still update. The actual metadata probes use a
// bounded two-worker pool and context cancellation.
func (s libraryScanner) scan(ctx context.Context, sources librarySources, prior libraryIndex, dir string, retryIncomplete bool) libraryScanResult {
	if s.inspect == nil {
		s.inspect = inspectVideoContext
	}
	if s.walk == nil {
		s.walk = filepath.WalkDir
	}
	if s.maxItems <= 0 {
		s.maxItems = maxLibraryItems
	}
	if s.maxWalk <= 0 {
		s.maxWalk = maxLibraryWalkEntries
	}
	result := libraryScanResult{index: prior}
	if len(sources.roots) > maxLibraryRoots || len(sources.files) > s.maxItems {
		result.err = errLibraryLimit
		return result
	}
	next := emptyLibraryIndex()
	entries, candidates := 0, 0
	// At most three additive inventory previews per scan. A first-time
	// collection is browsable by actual filename before slow probes
	// finish, but previews never alter the durable accepted index.
	previewBudget := 3
	preview := func(found []scanCandidate, root string, identity fileguard.RootRecord) {
		if s.preview == nil || previewBudget <= 0 || ctx.Err() != nil {
			return
		}
		fresh := 0
		for _, c := range found {
			if _, ok := prior.Items[c.key]; !ok {
				if _, done := next.Items[c.key]; !done {
					fresh++
				}
			}
		}
		if fresh == 0 || len(prior.Items)+len(next.Items)+fresh > s.maxItems*2 {
			return
		}
		draft := emptyLibraryIndex()
		maps.Copy(draft.Items, prior.Items)
		maps.Copy(draft.Signatures, prior.Signatures)
		maps.Copy(draft.Roots, prior.Roots)
		maps.Copy(draft.Items, next.Items)
		maps.Copy(draft.Signatures, next.Signatures)
		maps.Copy(draft.Roots, next.Roots)
		if root != "" {
			draft.Roots[root] = identity
		}
		for _, c := range found {
			if _, ok := draft.Items[c.key]; ok {
				continue
			}
			if len(draft.Items) >= s.maxItems {
				return
			}
			f := identify(c.key)
			f.Stamp = c.info.ModTime().UnixNano()
			draft.Items[c.key] = f // title only; duration/art are unknown.
		}
		draft.Paths = make([]string, 0, len(draft.Items))
		for k := range draft.Items {
			draft.Paths = append(draft.Paths, k)
		}
		slices.SortFunc(draft.Paths, func(x, y string) int {
			if c := cmpStamp(draft.Items[x], draft.Items[y]); c != 0 {
				return c
			}
			return strings.Compare(x, y)
		})
		previewBudget--
		s.preview(draft, slices.Clone(result.unavailable))
	}
	// Assign prior paths to roots once; not once for every visited file.
	// Up to 64 configured folders. Explicit files use a map.
	priorByRoot := make(map[string][]string, len(sources.roots))
	for _, key := range prior.Paths {
		for _, root := range sources.roots {
			if fileguard.WithinRoot(root, key) {
				priorByRoot[root] = append(priorByRoot[root], key)
			}
		}
	}
	retain := func(key string) {
		if _, ok := next.Items[key]; ok {
			return
		}
		if f, ok := prior.Items[key]; ok {
			next.Items[key] = f
			if sig, ok := prior.Signatures[key]; ok {
				next.Signatures[key] = sig
			}
		}
	}
	merge := func(rows []probeRow) {
		for _, r := range rows {
			if r.ok {
				next.Items[r.key] = r.film
				if r.signed {
					next.Signatures[r.key] = r.signature
				} else {
					delete(next.Signatures, r.key)
				}
			} else {
				retain(r.key)
			}
		}
	}
	markOffline := func(source string) { result.unavailable = append(result.unavailable, source) }
	var offlineRoots []string
	for _, root := range sources.roots {
		if e := ctx.Err(); e != nil {
			result.err = e
			return result
		}
		old, known := prior.Roots[root]
		now, e := fileguard.CurrentRoot(root)
		var found []scanCandidate
		if e == nil && known && !old.Matches(now) {
			e = errors.New("library folder points to a different physical location")
		}
		if e == nil {
			// Walk the resolved directory; logical keys retain the user's
			// original selected path. WalkDir does not traverse nested links.
			e = s.walk(now.Resolved, func(path string, d fs.DirEntry, walkErr error) error {
				if e := ctx.Err(); e != nil {
					return e
				}
				if walkErr != nil {
					return walkErr
				}
				entries++
				if entries > s.maxWalk {
					return errLibraryLimit
				}
				if d.Type()&os.ModeSymlink != 0 || d.IsDir() || !videoFile(path) {
					return nil
				}
				info, e := d.Info()
				if e != nil {
					return e
				}
				if !info.Mode().IsRegular() || info.Size() <= 0 {
					return nil
				}
				rel, e := filepath.Rel(now.Resolved, path)
				if e != nil || !filepath.IsLocal(rel) {
					return fs.ErrInvalid
				}
				key := filepath.Join(root, rel)
				candidates++
				if candidates > s.maxItems {
					return errLibraryLimit
				}
				candidate := candidateFor(key, path, info)
				candidate.root, candidate.trust = root, now
				found = append(found, candidate)
				return nil
			})
		}
		if errors.Is(e, errLibraryLimit) || ctx.Err() != nil {
			result.err = e
			if ctx.Err() != nil {
				result.err = ctx.Err()
			}
			return result
		}
		if e == nil {
			fresh, err := fileguard.CurrentRoot(root)
			if err != nil || !now.Matches(fresh) {
				e = errors.New("library folder changed during scan")
			}
		}
		// A version-one cache has no physical root fingerprint. A now
		// empty directory may just be an unmounted drive; preserve it
		// until the original returns or the user removes/adds the source.
		if e == nil && len(found) == 0 && old.Physical == "" && len(priorByRoot[root]) > 0 {
			e = errors.New("library folder is unexpectedly empty")
		}
		if e == nil {
			preview(found, root, now)
			rows, probed, reused := s.probe(ctx, found, prior, next, dir, retryIncomplete)
			result.probed += probed
			result.reused += reused
			if ctx.Err() != nil {
				result.err = ctx.Err()
				return result
			}
			fresh, err := fileguard.CurrentRoot(root)
			if err != nil || !now.Matches(fresh) {
				e = errors.New("library folder changed while reading videos")
			} else {
				merge(rows)
				next.Roots[root] = fresh
			}
		}
		if e != nil {
			markOffline(root)
			offlineRoots = append(offlineRoots, root)
			if known {
				next.Roots[root] = old
			}
			for _, key := range priorByRoot[root] {
				retain(key)
			}
		}
	}
	// Explicit files remain independent sources, except an explicit path
	// under a known unavailable root must not read a replacement mount.
	var explicit []scanCandidate
	for _, key := range sources.files {
		if e := ctx.Err(); e != nil {
			result.err = e
			return result
		}
		if !videoFile(key) {
			continue
		}
		if slices.ContainsFunc(offlineRoots, func(root string) bool { return fileguard.WithinRoot(root, key) }) {
			retain(key)
			continue
		}
		if _, ok := next.Items[key]; ok {
			continue
		}
		info, e := os.Lstat(key)
		if e != nil || !info.Mode().IsRegular() {
			markOffline(key)
			retain(key)
			continue
		}
		if info.Size() <= 0 {
			continue
		}
		candidates++
		if candidates > s.maxItems {
			result.err = errLibraryLimit
			return result
		}
		candidate := candidateFor(key, key, info)
		for root, trust := range next.Roots {
			if len(root) > len(candidate.root) && fileguard.WithinRoot(root, key) {
				candidate.root, candidate.trust = root, trust
			}
		}
		if candidate.root != "" && !fileguard.TrustedDescendant(candidate.root, candidate.trust, key) {
			markOffline(key)
			retain(key)
			continue
		}
		explicit = append(explicit, candidate)
	}
	preview(explicit, "", fileguard.RootRecord{})
	rows, probed, reused := s.probe(ctx, explicit, prior, next, dir, retryIncomplete)
	result.probed += probed
	result.reused += reused
	if e := ctx.Err(); e != nil {
		result.err = e
		return result
	}
	merge(rows)
	if len(next.Items) > s.maxItems {
		result.err = errLibraryLimit
		return result
	}

	// Unchanged inventory keeps its immutable previous maps/slice. No
	// re-sorting, full UI copy or index write on an idle watcher poll.
	if maps.Equal(next.Items, prior.Items) && maps.Equal(next.Signatures, prior.Signatures) && maps.Equal(next.Roots, prior.Roots) && len(prior.Paths) == len(next.Items) {
		return result
	}
	next.Paths = make([]string, 0, len(next.Items))
	for key := range next.Items {
		next.Paths = append(next.Paths, key)
	}
	slices.SortFunc(next.Paths, func(x, y string) int {
		if c := cmpStamp(next.Items[x], next.Items[y]); c != 0 {
			return c
		}
		return strings.Compare(x, y)
	})
	result.index = next
	result.changed = true
	return result
}

type probeRow struct {
	key        string
	film       film
	signature  videoSignature
	signed, ok bool
}

func (s libraryScanner) probe(ctx context.Context, found []scanCandidate, prior, already libraryIndex, dir string, retryIncomplete bool) ([]probeRow, int, int) {
	rows := make([]probeRow, len(found))
	var jobs []int
	reused := 0
	for i, c := range found {
		rows[i].key = c.key
		// Overlapping configured roots can have the same logical key.
		if f, ok := already.Items[c.key]; ok && already.Signatures[c.key] == c.signature {
			rows[i] = probeRow{key: c.key, film: f, signature: c.signature, signed: true, ok: true}
			reused++
			continue
		}
		old, ok := prior.Items[c.key]
		sig, signed := prior.Signatures[c.key]
		incomplete := old.Seconds <= 0 || old.Art == ""
		if retryIncomplete && !incomplete && cacheArtPath(dir, old.Art) {
			st, e := os.Lstat(old.Art)
			incomplete = e != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > maxPosterBytes
		}
		if ok && signed && sig == c.signature && !(retryIncomplete && incomplete) {
			rows[i] = probeRow{key: c.key, film: old, signature: sig, signed: true, ok: true}
			reused++
			continue
		}
		jobs = append(jobs, i)
	}
	if len(jobs) == 0 {
		return rows, 0, reused
	}
	var next atomic.Int64
	var probed atomic.Int64
	var wg sync.WaitGroup
	for range min(2, len(jobs)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				if ctx.Err() != nil {
					return
				}
				j := int(next.Add(1) - 1)
				if j >= len(jobs) {
					return
				}
				i := jobs[j]
				c := found[i]
				if !c.stillCurrent() {
					continue
				}
				probed.Add(1)
				f := s.inspect(ctx, c.key, c.path, dir, c.info)
				if ctx.Err() != nil || !c.stillCurrent() || !validIndexFilm(f) {
					continue
				}
				if !allowedFilmArt(dir, c.key, f.Art) {
					f.Art = ""
				}
				rows[i] = probeRow{key: c.key, film: f, signature: c.signature, signed: true, ok: true}
			}
		}()
	}
	wg.Wait()
	return rows, int(probed.Load()), reused
}

func (r libraryScanResult) notice() string {
	if r.err != nil && !errors.Is(r.err, context.Canceled) {
		return r.err.Error()
	}
	if n := len(r.unavailable); n > 0 {
		return fmt.Sprintf("%d library source(s) unavailable. Cached videos retained.", n)
	}
	return ""
}
