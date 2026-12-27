package app

import (
	"bytes"
	"container/list"
	"image"
	"math"
	"os"
	"path/filepath"
	"tonton/internal/fileguard"

	"github.com/egoist/mygo/ui"
	xdraw "golang.org/x/image/draw"
)

const (
	maxCardSide         = 512
	maxCardPixels       = 140_000
	maxCardRows         = 64
	maxCardBytes  int64 = 24 << 20
	maxHeroSide         = 1600
	maxHeroPixels       = 1_500_000
	maxHeroRows         = 8
	maxHeroBytes  int64 = 24 << 20
)

type thumbnailEntry struct {
	key, art string
	source   ui.ImageSource
	cost     int64
}
type thumbnailLRU struct {
	rows     map[string]*list.Element
	order    list.List
	bytes    int64
	maxRows  int
	maxBytes int64
}

// Separate card and hero tiers. A single 24-entry cache would miss every
// frame while the 30-card grid visits its rows in order; hero images must
// not evict that working set. These are bounds on the retained compact
// bitmap-source pixels, not on renderer/GPU memory or transient decoding.
type thumbnailCache struct {
	cards, heroes thumbnailLRU
	worker        *thumbnailWorker
}

func (c *thumbnailCache) tier(large bool) *thumbnailLRU {
	if large {
		c.heroes.maxRows, c.heroes.maxBytes = maxHeroRows, maxHeroBytes
		return &c.heroes
	}
	c.cards.maxRows, c.cards.maxBytes = maxCardRows, maxCardBytes
	return &c.cards
}
func (c *thumbnailLRU) remove(e *list.Element) {
	row := e.Value.(thumbnailEntry)
	delete(c.rows, row.key)
	c.order.Remove(e)
	c.bytes -= row.cost
}
func (c *thumbnailLRU) invalidate(key string) {
	if e := c.rows[key]; e != nil {
		c.remove(e)
	}
}
func (c *thumbnailCache) invalidate(key string) {
	if c.worker != nil {
		c.worker.cancelKey(key)
	}
	c.cards.invalidate(key)
	c.heroes.invalidate(key)
}
func (c *thumbnailLRU) retryMissing() {
	for e := c.order.Back(); e != nil; {
		prev := e.Prev()
		if e.Value.(thumbnailEntry).source == nil {
			c.remove(e)
		}
		e = prev
	}
}
func (c *thumbnailCache) retryMissing() {
	c.cards.retryMissing()
	c.heroes.retryMissing()
}
func (c *thumbnailLRU) lookup(key, art string) (ui.ImageSource, bool) {
	if e := c.rows[key]; e != nil {
		row := e.Value.(thumbnailEntry)
		if row.art == art {
			c.order.MoveToFront(e)
			return row.source, true
		}
		c.remove(e)
	}
	return nil, false
}
func (c *thumbnailLRU) get(key, art string, load func() (ui.ImageSource, int64)) ui.ImageSource {
	if src, ok := c.lookup(key, art); ok {
		return src
	}
	src, cost := load()
	return c.put(key, art, src, cost)
}
func (c *thumbnailLRU) put(key, art string, src ui.ImageSource, cost int64) ui.ImageSource {
	c.invalidate(key)
	if src == nil {
		cost = 0
	}
	if cost < 0 || cost > c.maxBytes {
		return src // impossible with current thumbnail size policy
	}
	if c.rows == nil {
		c.rows = make(map[string]*list.Element)
	}
	c.rows[key] = c.order.PushFront(thumbnailEntry{key, art, src, cost})
	c.bytes += cost
	for c.order.Len() > c.maxRows || c.bytes > c.maxBytes {
		c.remove(c.order.Back())
	}
	return src
}

func thumbnailDimensions(width, height int, large bool) (int, int) {
	side, pixels := maxCardSide, maxCardPixels
	if large {
		side, pixels = maxHeroSide, maxHeroPixels
	}
	scale := math.Min(1, float64(side)/float64(max(width, height)))
	scale = math.Min(scale, math.Sqrt(float64(pixels)/(float64(width)*float64(height))))
	return max(1, int(float64(width)*scale)), max(1, int(float64(height)*scale))
}
func decodeThumbnail(data []byte, large bool) (ui.ImageSource, int64) {
	if !validPosterData(data) {
		return nil, 0
	}
	cfg, format, e := image.DecodeConfig(bytes.NewReader(data))
	if e != nil || (format != "jpeg" && format != "png") {
		return nil, 0
	}
	src, _, e := image.Decode(bytes.NewReader(data))
	if e != nil || src.Bounds().Dx() != cfg.Width || src.Bounds().Dy() != cfg.Height {
		return nil, 0
	}
	w, h := thumbnailDimensions(cfg.Width, cfg.Height, large)
	// The target owns a tight RGBA allocation. Never keep a SubImage or
	// decoder backing buffer containing the full-size original.
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	if w == cfg.Width && h == cfg.Height {
		xdraw.Draw(dst, dst.Bounds(), src, src.Bounds().Min, xdraw.Src)
	} else {
		xdraw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Src, nil)
	}
	return ui.NewBitmap(dst), int64(len(dst.Pix))
}

func (a *app) art(k string) ui.ImageSource { return a.artVariant(k, true) }
func (a *app) artVariant(k string, large bool) ui.ImageSource {
	art := a.items[k].Art
	tier := a.thumbnails.tier(large)
	if src, ok := tier.lookup(k, art); ok {
		return src
	}
	job := a.thumbnailJob(k, art, large)
	if art == "" || !job.allowed {
		return tier.put(k, art, nil, 0)
	}
	if a.win == nil && a.thumbnails.worker == nil {
		// Tests render without an event loop; deterministic fixture path.
		src, cost := loadThumbnail(job)
		return tier.put(k, art, src, cost)
	}
	if a.libraryScan.closed {
		return nil
	}
	if a.thumbnails.worker == nil {
		a.thumbnails.worker = newThumbnailWorker(a, nil, nil)
	}
	a.thumbnails.worker.request(job)
	return nil
}

func loadThumbnail(job thumbnailJob) (ui.ImageSource, int64) {
	if !job.allowed {
		return nil, 0
	}
	if job.cacheArt {
		if st, e := os.Lstat(filepath.Join(job.dir, "art")); e != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return nil, 0
		}
	}
	if !job.rootMatches() {
		return nil, 0
	}
	var b []byte
	var e error
	if job.root != "" && !job.cacheArt {
		b, e = fileguard.ReadIndexedFile(job.root, job.trust, job.art, maxPosterBytes)
	} else {
		b, e = fileguard.ReadFile(job.art, maxPosterBytes)
	}
	if e != nil || !job.rootMatches() {
		return nil, 0
	}
	return decodeThumbnail(b, job.large)
}
