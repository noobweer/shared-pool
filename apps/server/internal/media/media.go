package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/HugoSmits86/nativewebp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	MaxFullDim    = 2400
	MaxThumbDim   = 640
	MaxRawBytes   = 25 << 20 // 25MB
	MaxInputDim   = 12000
	MaxInputPix   = 36_000_000 // 36MP decompression bomb guard
	fullJPEGQual  = 86
	thumbJPEGQual = 82
)

// Bound concurrent full-resolution image decodes to prevent OOM under burst uploads.
var decodeSem = make(chan struct{}, max(2, min(4, runtime.GOMAXPROCS(0))))

var (
	ErrImageTooLarge = errors.New("image dimensions exceed safety limit")
	ErrInvalidPath   = errors.New("invalid media path")
)

type StoredMedia struct {
	MediaPath string
	ThumbPath string
	SHA256    string
	Width     int
	Height    int
}

// HashBytes returns the lowercase hex SHA-256 digest of raw image bytes.
func HashBytes(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

type Store struct {
	RootDir string
}

// ImageMIMEType returns the MIME type inferred from a stored media filename extension.
func ImageMIMEType(rel string) string {
	lower := strings.ToLower(rel)
	switch {
	case strings.HasSuffix(lower, ".jpg"), strings.HasSuffix(lower, ".jpeg"):
		return "image/jpeg"
	case strings.HasSuffix(lower, ".png"):
		return "image/png"
	case strings.HasSuffix(lower, ".gif"):
		return "image/gif"
	default:
		return "image/webp"
	}
}

func NewStore(rootDir string) (*Store, error) {
	abs, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, fmt.Errorf("resolve media root: %w", err)
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, fmt.Errorf("create media root: %w", err)
	}
	return &Store{RootDir: abs}, nil
}

// SafeAbsPath validates that rel stays strictly inside RootDir (blocks ../ traversal).
func (s *Store) SafeAbsPath(rel string) (string, error) {
	if rel == "" || strings.ContainsRune(rel, '\x00') {
		return "", ErrInvalidPath
	}
	cleaned := filepath.Clean(filepath.FromSlash(strings.TrimLeft(rel, "/")))
	if cleaned == "." || strings.HasPrefix(cleaned, "..") || filepath.IsAbs(cleaned) {
		return "", ErrInvalidPath
	}
	abs := filepath.Join(s.RootDir, cleaned)
	prefix := filepath.Clean(s.RootDir) + string(filepath.Separator)
	if !strings.HasPrefix(abs, prefix) {
		return "", ErrInvalidPath
	}
	return abs, nil
}

// SaveImage reads raw bytes up to MaxRawBytes, validates bounds, corrects EXIF orientation,
// and atomically stores full + thumbnail files.
func (s *Store) SaveImage(shortID string, r io.Reader) (*StoredMedia, error) {
	if r == nil {
		return nil, errors.New("empty image reader")
	}
	raw, err := io.ReadAll(io.LimitReader(r, MaxRawBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read image: %w", err)
	}
	if len(raw) > MaxRawBytes {
		return nil, ErrImageTooLarge
	}
	return s.SaveImageBytes(shortID, raw, "")
}

// SaveImageBytes stores pre-read raw image bytes without re-reading or re-hashing when precomputedSHA is provided.
func (s *Store) SaveImageBytes(shortID string, raw []byte, precomputedSHA string) (*StoredMedia, error) {
	if len(raw) == 0 {
		return nil, errors.New("empty image bytes")
	}
	if len(raw) > MaxRawBytes {
		return nil, ErrImageTooLarge
	}

	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("decode image header: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxInputDim || cfg.Height > MaxInputDim || int64(cfg.Width)*int64(cfg.Height) > MaxInputPix {
		return nil, ErrImageTooLarge
	}

	decodeSem <- struct{}{}
	defer func() { <-decodeSem }()

	img, decodedFormat, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}
	if format == "" {
		format = decodedFormat
	}
	fullImg := resizeToMax(img, MaxFullDim)
	if strings.EqualFold(format, "jpeg") {
		if orient := parseJPEGOrientation(raw); orient > 1 {
			fullImg = applyOrientation(fullImg, orient)
		}
	}

	now := time.Now().UTC()
	relDir := filepath.ToSlash(filepath.Join(now.Format("2006"), now.Format("01")))
	absDir := filepath.Join(s.RootDir, now.Format("2006"), now.Format("01"))
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return nil, fmt.Errorf("create media subdir: %w", err)
	}

	thumbImg := resizeToMax(fullImg, MaxThumbDim)
	alpha := hasTransparency(fullImg)
	preferWebP := strings.EqualFold(format, "png") || strings.EqualFold(format, "gif") || alpha

	fullName, fullPath, err := saveBestFormat(absDir, shortID, "full", fullImg, preferWebP, alpha, fullJPEGQual)
	if err != nil {
		return nil, fmt.Errorf("encode full image: %w", err)
	}
	thumbName, _, err := saveBestFormat(absDir, shortID, "thumb", thumbImg, preferWebP, alpha, thumbJPEGQual)
	if err != nil {
		_ = os.Remove(fullPath)
		return nil, fmt.Errorf("encode thumb image: %w", err)
	}

	sha := precomputedSHA
	if sha == "" {
		sha = HashBytes(raw)
	}
	b := fullImg.Bounds()
	return &StoredMedia{
		MediaPath: relDir + "/" + fullName,
		ThumbPath: relDir + "/" + thumbName,
		SHA256:    sha,
		Width:     b.Dx(),
		Height:    b.Dy(),
	}, nil
}

func normalizeKeepPath(raw string) string {
	cleaned := filepath.Clean(filepath.FromSlash(strings.TrimLeft(strings.TrimSpace(raw), "/")))
	if cleaned == "." || strings.HasPrefix(cleaned, "..") || filepath.IsAbs(cleaned) {
		return ""
	}
	return filepath.ToSlash(cleaned)
}

// CleanOrphans deletes stored image files and stale temp files under RootDir that are not in keep
// and whose modification time is older than minAge.
// Refuses non-positive minAge to protect in-flight uploads and normalizes keep entries to match SafeAbsPath.
func (s *Store) CleanOrphans(keep map[string]struct{}, minAge time.Duration) (int, error) {
	if minAge <= 0 {
		return 0, fmt.Errorf("minAge must be positive, got %v", minAge)
	}
	normKeep := make(map[string]struct{}, len(keep))
	for k := range keep {
		if nk := normalizeKeepPath(k); nk != "" {
			normKeep[nk] = struct{}{}
		}
	}
	cutoff := time.Now().Add(-minAge)
	removed := 0
	err := filepath.WalkDir(s.RootDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.ModTime().After(cutoff) {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".sp-media-") {
			if rmErr := os.Remove(path); rmErr == nil {
				removed++
			}
			return nil
		}
		rel, err := filepath.Rel(s.RootDir, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if _, ok := normKeep[rel]; ok {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(name))
		switch ext {
		case ".webp", ".jpg", ".jpeg", ".png", ".gif":
			if rmErr := os.Remove(path); rmErr == nil {
				removed++
			}
		}
		return nil
	})
	return removed, err
}

func (s *Store) Delete(relPaths ...string) {
	for _, p := range relPaths {
		if abs, err := s.SafeAbsPath(p); err == nil {
			_ = os.Remove(abs)
		}
	}
}

func resizeToMax(src image.Image, maxDim int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxDim && h <= maxDim {
		return src
	}
	var nw, nh int
	if w >= h {
		nw = maxDim
		nh = max(1, h*maxDim/w)
	} else {
		nh = maxDim
		nw = max(1, w*maxDim/h)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, nw, nh))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	return dst
}

func hasTransparency(img image.Image) bool {
	if op, ok := img.(interface{ Opaque() bool }); ok {
		return !op.Opaque()
	}
	return false
}

func saveBestFormat(absDir, shortID, suffix string, img image.Image, preferWebP bool, alpha bool, jpegQuality int) (string, string, error) {
	var data []byte
	ext := ".jpg"

	if preferWebP || alpha {
		var webpBuf bytes.Buffer
		wErr := nativewebp.Encode(&webpBuf, img, &nativewebp.Options{UseExtendedFormat: false})
		if wErr == nil {
			if alpha {
				data = webpBuf.Bytes()
				ext = ".webp"
			} else {
				var jpegBuf bytes.Buffer
				if jErr := jpeg.Encode(&jpegBuf, img, &jpeg.Options{Quality: jpegQuality}); jErr == nil && jpegBuf.Len() < webpBuf.Len() {
					data = jpegBuf.Bytes()
					ext = ".jpg"
				} else {
					data = webpBuf.Bytes()
					ext = ".webp"
				}
			}
		}
	}

	if len(data) == 0 {
		var jpegBuf bytes.Buffer
		if err := jpeg.Encode(&jpegBuf, img, &jpeg.Options{Quality: jpegQuality}); err != nil {
			return "", "", err
		}
		data = jpegBuf.Bytes()
		ext = ".jpg"
	}

	name := shortID + "_" + suffix + ext
	finalPath := filepath.Join(absDir, name)
	if err := writeFileAtomic(absDir, finalPath, data); err != nil {
		return "", "", err
	}
	return name, finalPath, nil
}

func writeFileAtomic(dir, finalPath string, data []byte) error {
	tmp, err := os.CreateTemp(dir, ".sp-media-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Chmod(tmpPath, 0o644); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}
