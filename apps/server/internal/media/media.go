package media

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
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
	MaxFullDim   = 2400
	MaxThumbDim  = 640
	MaxRawBytes  = 25 << 20 // 25MB
	MaxInputDim  = 12000
	MaxInputPix  = 36_000_000 // 36MP decompression bomb guard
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
	Width     int
	Height    int
}

type Store struct {
	RootDir string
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

// SaveImage validates pixel bounds (preventing decompression bombs) and stores full + thumbnail WebP.
func (s *Store) SaveImage(shortID string, r io.Reader) (*StoredMedia, error) {
	raw, err := io.ReadAll(io.LimitReader(r, MaxRawBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read image: %w", err)
	}
	if len(raw) > MaxRawBytes {
		return nil, ErrImageTooLarge
	}

	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("decode image header: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxInputDim || cfg.Height > MaxInputDim || int64(cfg.Width)*int64(cfg.Height) > MaxInputPix {
		return nil, ErrImageTooLarge
	}

	decodeSem <- struct{}{}
	defer func() { <-decodeSem }()

	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}

	now := time.Now().UTC()
	relDir := filepath.ToSlash(filepath.Join(now.Format("2006"), now.Format("01")))
	absDir := filepath.Join(s.RootDir, now.Format("2006"), now.Format("01"))
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return nil, fmt.Errorf("create media subdir: %w", err)
	}

	fullImg := resizeToMax(img, MaxFullDim)
	thumbImg := resizeToMax(img, MaxThumbDim)

	fullName := shortID + "_full.webp"
	fullPath := filepath.Join(absDir, fullName)
	if err := encodeWebP(fullPath, fullImg); err != nil {
		_ = os.Remove(fullPath)
		fullName = shortID + "_full.jpg"
		fullPath = filepath.Join(absDir, fullName)
		if jErr := encodeJPEG(fullPath, fullImg, 88); jErr != nil {
			_ = os.Remove(fullPath)
			return nil, fmt.Errorf("encode full image: %w", jErr)
		}
	}

	thumbName := shortID + "_thumb.webp"
	thumbPath := filepath.Join(absDir, thumbName)
	if err := encodeWebP(thumbPath, thumbImg); err != nil {
		_ = os.Remove(thumbPath)
		thumbName = shortID + "_thumb.jpg"
		thumbPath = filepath.Join(absDir, thumbName)
		if jErr := encodeJPEG(thumbPath, thumbImg, 82); jErr != nil {
			_ = os.Remove(thumbPath)
			_ = os.Remove(fullPath) // Avoid leaving orphan full image
			return nil, fmt.Errorf("encode thumb image: %w", jErr)
		}
	}

	b := fullImg.Bounds()
	return &StoredMedia{
		MediaPath: relDir + "/" + fullName,
		ThumbPath: relDir + "/" + thumbName,
		Width:     b.Dx(),
		Height:    b.Dy(),
	}, nil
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

func encodeWebP(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	err = nativewebp.Encode(f, img, &nativewebp.Options{UseExtendedFormat: false})
	cErr := f.Close()
	if err != nil {
		return err
	}
	return cErr
}

func encodeJPEG(path string, img image.Image, quality int) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	err = jpeg.Encode(f, img, &jpeg.Options{Quality: quality})
	cErr := f.Close()
	if err != nil {
		return err
	}
	return cErr
}
