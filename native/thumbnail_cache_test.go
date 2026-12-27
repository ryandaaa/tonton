package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Entirely synthetic flat-color fixtures. No actual video frame, user's
// photo, external image, protected music or other media is used.
func syntheticPosterPNG(t testing.TB, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.RGBA{R: 64, G: 103, B: 131, A: 255}}, image.Point{}, draw.Src)
	var b bytes.Buffer
	if e := png.Encode(&b, img); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
func TestThumbnailDecodeBounds016(t *testing.T) {
	for _, dims := range [][2]int{{40, 30}, {3200, 1800}, {1800, 3200}, {3000, 3000}, {8192, 1}, {1, 8192}} {
		data := syntheticPosterPNG(t, dims[0], dims[1])
		for _, large := range []bool{false, true} {
			src, cost := decodeThumbnail(data, large)
			w, h := ui.ImageSize(src)
			wantW, wantH := thumbnailDimensions(dims[0], dims[1], large)
			maxSide, maxPixels := maxCardSide, maxCardPixels
			if large {
				maxSide, maxPixels = maxHeroSide, maxHeroPixels
			}
			if src == nil || int(w) != wantW || int(h) != wantH || max(w, h) > float32(maxSide) ||
				int(w*h) > maxPixels || cost != int64(w*h*4) {
				t.Fatalf("%v large=%v -> %.0fx%.0f cost=%d", dims, large, w, h, cost)
			}
		}
	}
	var jpg bytes.Buffer
	if e := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 120, 80)), nil); e != nil {
		t.Fatal(e)
	}
	if src, cost := decodeThumbnail(jpg.Bytes(), true); src == nil || cost != 120*80*4 {
		t.Fatal("JPEG support lost", src, cost)
	}
	// Modify a valid tiny PNG's IHDR + CRC so DecodeConfig reports a
	// forbidden width. The actual decoder must never allocate its pixels.
	small := syntheticPosterPNG(t, 16, 16)
	oversized := bytes.Clone(small)
	binary.BigEndian.PutUint32(oversized[16:20], 9000)
	binary.BigEndian.PutUint32(oversized[29:33], crc32.ChecksumIEEE(oversized[12:29]))
	for _, data := range [][]byte{nil, []byte("not an image"), small[:len(small)-16], oversized, make([]byte, maxPosterBytes+1)} {
		if src, cost := decodeThumbnail(data, true); src != nil || cost != 0 {
			t.Fatal("unsafe or truncated poster accepted", cost)
		}
	}
}

func TestThumbnailCacheWorkingSetAndEviction016(t *testing.T) {
	dir := t.TempDir()
	a := newApp("")
	cardData := syntheticPosterPNG(t, 800, 600)
	heroData := syntheticPosterPNG(t, 2200, 2200)
	cards := make([]ui.ImageSource, 44)
	keys := make([]string, len(cards))
	for i := range cards {
		k := fmt.Sprintf("card-%d.mkv", i)
		path := filepath.Join(dir, fmt.Sprintf("card-%d.png", i))
		if e := os.WriteFile(path, cardData, 0600); e != nil {
			t.Fatal(e)
		}
		a.items[k] = film{Art: path}
		keys[i] = k
		cards[i] = a.artVariant(k, false)
		if cards[i] == nil || a.thumbnails.cards.bytes > maxCardBytes {
			t.Fatal("card missing or cache unbounded", i)
		}
	}
	if len(a.thumbnails.cards.rows) != len(cards) {
		t.Fatal("full card working set did not fit")
	}
	for range 2 {
		for i, k := range keys {
			if got := a.artVariant(k, false); got != cards[i] {
				t.Fatal("repeated page decoded/evicted a card", i)
			}
		}
	}
	firstHero := "hero-0.mkv"
	for i := range 4 {
		k := fmt.Sprintf("hero-%d.mkv", i)
		path := filepath.Join(dir, fmt.Sprintf("hero-%d.png", i))
		if e := os.WriteFile(path, heroData, 0600); e != nil {
			t.Fatal(e)
		}
		a.items[k] = film{Art: path}
		if src := a.artVariant(k, true); src == nil {
			t.Fatal("hero missing", i)
		}
	}
	if len(a.thumbnails.heroes.rows) != 4 || len(a.thumbnails.cards.rows) != 44 ||
		a.thumbnails.cards.bytes+a.thumbnails.heroes.bytes > maxCardBytes+maxHeroBytes {
		t.Fatal("hero/card tiers violated", a.thumbnails.cards.bytes, a.thumbnails.heroes.bytes)
	}
	// A fifth high-resolution hero exceeds 24MiB; only the oldest
	// hero should be evicted, never the warm page's card thumbnails.
	fifth := "hero-4.mkv"
	path := filepath.Join(dir, "hero-4.png")
	if e := os.WriteFile(path, heroData, 0600); e != nil {
		t.Fatal(e)
	}
	a.items[fifth] = film{Art: path}
	if a.artVariant(fifth, true) == nil {
		t.Fatal("fifth hero missing")
	}
	if a.thumbnails.heroes.rows[firstHero] != nil || a.thumbnails.heroes.rows[fifth] == nil ||
		len(a.thumbnails.cards.rows) != 44 || a.thumbnails.heroes.bytes > maxHeroBytes {
		t.Fatal("large cache not evicted independently")
	}
	before := a.thumbnails.heroes.bytes
	a.thumbnails.invalidate(fifth)
	if a.thumbnails.heroes.bytes >= before || a.thumbnails.heroes.rows[fifth] != nil {
		t.Fatal("invalidation lost byte accounting")
	}
	// Missing posters use bounded zero-byte rows, not one failed read
	// per render or an unbounded negative cache.
	for i := range 150 {
		key := fmt.Sprintf("absent-%d.mkv", i)
		a.items[key] = film{Art: filepath.Join(dir, key+".png")}
		if a.artVariant(key, false) != nil || a.artVariant(key, true) != nil {
			t.Fatal("absent thumbnail")
		}
		if len(a.thumbnails.cards.rows) > maxCardRows || len(a.thumbnails.heroes.rows) > maxHeroRows {
			t.Fatal("negative entries bypassed row cap")
		}
	}
	a.thumbnails.retryMissing()
	for _, tier := range []*thumbnailLRU{&a.thumbnails.cards, &a.thumbnails.heroes} {
		for _, e := range tier.rows {
			if e.Value.(thumbnailEntry).source == nil {
				t.Fatal("negative retry did not clear missing row")
			}
		}
	}
}

func TestThumbnailSignatureAndOfflineInvalidation016(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	key := filepath.Join(root, "Local.mkv")
	poster := filepath.Join(root, "Local.png")
	if e := os.WriteFile(poster, syntheticPosterPNG(t, 80, 60), 0600); e != nil {
		t.Fatal(e)
	}
	a := newApp(dir)
	a.Roots = []string{root}
	a.libraryScan.sources = newLibrarySources(a.Roots, nil)
	x := emptyLibraryIndex()
	x.Paths = []string{key}
	x.Items[key] = film{Name: "Local", Art: poster}
	x.Signatures[key] = videoSignature{Media: fileStamp{Size: 1}, Poster: poster, PosterStamp: fileStamp{Size: 100}}
	a.publishLibraryIndex(x)
	a.libraryScan.snapshot = x
	card, hero := a.artVariant(key, false), a.artVariant(key, true)
	if card == nil || hero == nil {
		t.Fatal("valid local sidecar refused")
	}
	// Same video timestamp/art path, new sidecar signature.
	if e := os.WriteFile(poster, syntheticPosterPNG(t, 90, 70), 0600); e != nil {
		t.Fatal(e)
	}
	next := emptyLibraryIndex()
	next.Paths = []string{key}
	next.Items[key] = x.Items[key]
	next.Signatures[key] = videoSignature{Media: fileStamp{Size: 1}, Poster: poster, PosterStamp: fileStamp{Size: 200}}
	a.publishLibraryIndex(next)
	a.libraryScan.snapshot = next
	if a.thumbnails.cards.rows[key] != nil || a.thumbnails.heroes.rows[key] != nil {
		t.Fatal("sidecar-only change did not invalidate both variants")
	}
	if w, h := ui.ImageSize(a.artVariant(key, false)); w != 90 || h != 70 {
		t.Fatal("sidecar not reloaded", w, h)
	}
	a.thumbnails.invalidate(key)
	a.libraryScan.setUnavailable([]string{root})
	if a.artVariant(key, false) != nil {
		t.Fatal("offline sidecar read")
	}
	// Unchanged metadata, source restored: the blocked negative row must
	// be retried and not hide artwork indefinitely.
	a.finishLibraryScan(a.libraryScan.generation, context.Background(), libraryScanResult{index: next})
	if a.artVariant(key, false) == nil {
		t.Fatal("restored sidecar remained negative")
	}
	// A forged/outside art path is never read even if a valid picture.
	foreign := filepath.Join(t.TempDir(), "outside.png")
	if e := os.WriteFile(foreign, syntheticPosterPNG(t, 16, 16), 0600); e != nil {
		t.Fatal(e)
	}
	a.items[key] = film{Name: "Untrusted", Art: foreign}
	if src := a.artVariant(key, false); src != nil {
		t.Fatal("arbitrary artwork path admitted")
	}
	a.closeLibraryWorker()
}

func TestLibraryIndexEmptyRecoveryNotice016(t *testing.T) {
	for _, priorNotice := range []string{"", "A more important settings recovery warning"} {
		t.Run(fmt.Sprint(priorNotice != ""), func(t *testing.T) {
			dir := t.TempDir()
			if e := os.WriteFile(filepath.Join(dir, "index.json"), []byte("{"), 0600); e != nil {
				t.Fatal(e)
			}
			a := &app{dir: dir, items: map[string]film{}, notice: priorNotice}
			a.loadIndex()
			want := priorNotice
			if want == "" {
				want = libraryIndexReadWarning
			}
			if !a.libraryScan.indexNeedsRewrite || a.notice != want {
				t.Fatal("index recovery hid state warning", a.notice)
			}
			a.finishLibraryScan(a.libraryScan.generation, context.Background(), libraryScanResult{index: emptyLibraryIndex()})
			if a.libraryScan.indexNeedsRewrite || a.notice != priorNotice || a.libraryScan.writer == nil {
				t.Fatal("empty successful rebuild not persisted or warning not preserved", a.notice)
			}
			a.closeLibraryWorker()
			if got, e := readIndex(dir, newLibrarySources(nil, nil)); e != nil || len(got.Paths) != 0 {
				t.Fatal("bad empty index not replaced", got, e)
			}
		})
	}
}

func BenchmarkThumbnailDecode016(b *testing.B) {
	data := syntheticPosterPNG(b, 3200, 1800)
	for _, large := range []bool{false, true} {
		label := "card"
		if large {
			label = "hero"
		}
		b.Run(label, func(b *testing.B) {
			w, h := thumbnailDimensions(3200, 1800, large)
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if src, cost := decodeThumbnail(data, large); src == nil || cost != int64(w*h*4) {
					b.Fatal("thumbnail")
				}
			}
			b.ReportMetric(float64(w*h*4), "retained-pixel-bytes")
		})
	}
}
func BenchmarkThumbnailWarmPage016(b *testing.B) {
	dir := b.TempDir()
	data := syntheticPosterPNG(b, 1120, 630)
	a := newApp("")
	var keys []string
	for i := range 30 {
		key := fmt.Sprintf("card%d.mkv", i)
		path := filepath.Join(dir, fmt.Sprintf("%d.png", i))
		if e := os.WriteFile(path, data, 0600); e != nil {
			b.Fatal(e)
		}
		a.items[key] = film{Art: path}
		keys = append(keys, key)
		if a.artVariant(key, false) == nil {
			b.Fatal("missing thumbnail")
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		for _, k := range keys {
			if a.artVariant(k, false) == nil {
				b.Fatal("cache miss")
			}
		}
	}
	b.ReportMetric(float64(a.thumbnails.cards.bytes), "cache-pixel-bytes")
}
