package media

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/HugoSmits86/nativewebp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	MaxFullDim  = 2400
	MaxThumbDim = 640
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
	if err := os.MkdirAll(rootDir, 0o755); err != nil {
		return nil, fmt.Errorf("create media root: %w", err)
	}
	return &Store{RootDir: rootDir}, nil
}

// SaveImage decodes an uploaded/downloaded image and stores both full and thumbnail WebP files on disk.
func (s *Store) SaveImage(shortID string, r io.Reader) (*StoredMedia, error) {
	raw, err := io.ReadAll(io.LimitReader(r, 25<<20)) // 25MB limit
	if err != nil {
		return nil, fmt.Errorf("read image: %w", err)
	}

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
	thumbName := shortID + "_thumb.webp"

	if err := encodeWebP(filepath.Join(absDir, fullName), fullImg); err != nil {
		// Fallback to JPEG if WebP encoding fails for an exotic image format.
		fullName = shortID + "_full.jpg"
		if jErr := encodeJPEG(filepath.Join(absDir, fullName), fullImg, 88); jErr != nil {
			return nil, fmt.Errorf("encode full image: %w", err)
		}
	}

	if err := encodeWebP(filepath.Join(absDir, thumbName), thumbImg); err != nil {
		thumbName = shortID + "_thumb.jpg"
		if jErr := encodeJPEG(filepath.Join(absDir, thumbName), thumbImg, 82); jErr != nil {
			return nil, fmt.Errorf("encode thumb image: %w", err)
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
		if p == "" {
			continue
		}
		clean := filepath.Clean(filepath.FromSlash(p))
		_ = os.Remove(filepath.Join(s.RootDir, clean))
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
	defer f.Close()
	return nativewebp.Encode(f, img, &nativewebp.Options{UseExtendedFormat: false})
}

func encodeJPEG(path string, img image.Image, quality int) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return jpeg.Encode(f, img, &jpeg.Options{Quality: quality})
}
