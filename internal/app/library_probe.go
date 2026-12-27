package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"tonton/internal/fileguard"
)

type boundedProbeOutput struct {
	b      bytes.Buffer
	max    int
	cancel context.CancelFunc
}

func (w *boundedProbeOutput) Write(p []byte) (int, error) {
	if len(p) > w.max-w.b.Len() {
		w.cancel()
		return 0, fileguard.ErrFileTooLarge
	}
	return w.b.Write(p)
}
func runLibraryTool(parent context.Context, limit int, tool string, args ...string) []byte {
	if parent.Err() != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(parent, 14*time.Second)
	defer cancel()
	out := &boundedProbeOutput{max: limit, cancel: cancel}
	cmd := exec.CommandContext(ctx, tool, args...)
	cmd.Stdout = out
	cmd.Stderr = io.Discard
	cmd.WaitDelay = 2 * time.Second
	if e := cmd.Run(); e != nil || ctx.Err() != nil {
		return nil
	}
	return out.b.Bytes()
}
func parseVideoDuration(data []byte) float64 {
	v, e := strconv.ParseFloat(strings.TrimSpace(string(data)), 64)
	if e != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0
	}
	return v
}
func validPosterData(data []byte) bool {
	if len(data) == 0 || int64(len(data)) > maxPosterBytes {
		return false
	}
	cfg, _, e := image.DecodeConfig(bytes.NewReader(data))
	return e == nil && cfg.Width > 0 && cfg.Height > 0 && cfg.Width <= 8192 && cfg.Height <= 8192 && int64(cfg.Width)*int64(cfg.Height) <= 16_000_000
}

func ensureArtDirectory(dir string) (string, error) {
	if dir == "" {
		return "", errors.New("no app cache")
	}
	art := filepath.Join(dir, "art")
	if e := os.MkdirAll(art, 0700); e != nil {
		return "", e
	}
	st, e := os.Lstat(art)
	if e != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("unsafe art cache")
	}
	return art, nil
}
func inspectVideoContext(ctx context.Context, key, path, dir string, info os.FileInfo) film {
	f := identify(key)
	if info == nil || !info.Mode().IsRegular() || ctx.Err() != nil {
		return f
	}
	f.Stamp = info.ModTime().UnixNano()
	artDir, _ := ensureArtDirectory(dir)
	var stem string
	if artDir != "" {
		s := libraryStamp(info)
		hash := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d\x00%d\x00%d\x00%s", key, s.Modified, s.Size, s.Mode, s.Physical)))
		stem = filepath.Join(artDir, fmt.Sprintf("%x", hash))
	}
	if stem != "" {
		if b, e := fileguard.ReadFile(stem+".txt", 512); e == nil {
			f.Seconds = parseVideoDuration(b)
		}
	}
	if f.Seconds <= 0 {
		b := runLibraryTool(ctx, 512, "ffprobe", "-v", "error", "-protocol_whitelist", "file", "-format_whitelist", localVideoFormats, "-show_entries", "format=duration", "-of", "csv=p=0", path)
		f.Seconds = parseVideoDuration(b)
		if f.Seconds > 0 && stem != "" && ctx.Err() == nil {
			_ = fileguard.WriteFile(stem+".txt", []byte(strconv.FormatFloat(f.Seconds, 'g', -1, 64)))
		}
	}
	// Sidecar priority is unchanged; the cache key remains the logical
	// selected path when the user chose a symlinked source directory.
	if poster, _ := posterCandidate(key, path); poster != "" {
		f.Art = poster
		return f
	}
	if stem == "" || ctx.Err() != nil {
		return f
	}
	if b, e := fileguard.ReadFile(stem+".jpg", maxPosterBytes); e == nil && validPosterData(b) {
		f.Art = stem + ".jpg"
		return f
	}
	// Bound both stdout and generated frame dimensions, including an
	// unusually tall/large input. No network protocols or subprocess
	// output are retained beyond these limits.
	b := runLibraryTool(ctx, int(maxPosterBytes), "ffmpeg", "-nostdin", "-v", "error", "-protocol_whitelist", "file", "-format_whitelist", localVideoFormats, "-ss", fmt.Sprintf("%.3f", f.Seconds*.22), "-i", path, "-frames:v", "1", "-vf", "scale=1120:630:force_original_aspect_ratio=decrease:force_divisible_by=2", "-q:v", "3", "-f", "image2pipe", "-vcodec", "mjpeg", "pipe:1")
	if ctx.Err() == nil && validPosterData(b) && fileguard.WriteFile(stem+".jpg", b) == nil {
		f.Art = stem + ".jpg"
	}
	return f
}

// Retain the direct helper used by native media integration tests.
func inspect(k, dir string, info os.FileInfo) film {
	return inspectVideoContext(context.Background(), k, k, dir, info)
}
