package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"regexp"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
)

const (
	maxMediaSide = 4096
	thumbSide    = 160
	cardSide     = 640
	jpegQuality  = 80
)

var mediaIDPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

var mediaVariants = map[string]int{model.MediaThumb: thumbSide, model.MediaCard: cardSide}

type Store struct{ dir string }

func New(dir string) *Store { return &Store{dir: dir} }

// Header is decoded first so a small file claiming a huge canvas is refused before allocation.
func (s *Store) Prepare(r io.Reader) (model.PreparedMedia, error) {
	raw, err := io.ReadAll(io.LimitReader(r, model.MaxMediaBytes+1))
	if err != nil {
		return model.PreparedMedia{}, err
	}
	if len(raw) > model.MaxMediaBytes {
		return model.PreparedMedia{}, model.ErrMediaTooLarge
	}

	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return model.PreparedMedia{}, model.ErrMediaUnsupported
	}
	if format != "jpeg" && format != "png" && format != "webp" {
		return model.PreparedMedia{}, model.ErrMediaUnsupported
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxMediaSide || cfg.Height > maxMediaSide {
		return model.PreparedMedia{}, model.ErrMediaTooLarge
	}

	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return model.PreparedMedia{}, model.ErrMediaUnsupported
	}

	prepared := model.PreparedMedia{Variants: map[string][]byte{}}
	var cardW, cardH int
	for name, side := range mediaVariants {
		encoded, w, h, err := encodeVariant(src, side)
		if err != nil {
			return model.PreparedMedia{}, err
		}
		prepared.Variants[name] = encoded
		if name == model.MediaCard {
			cardW, cardH = w, h
		}
	}

	sum := sha256.Sum256(prepared.Variants[model.MediaCard])
	prepared.Object = entity.MediaObjectView{
		ID: hex.EncodeToString(sum[:]), Mime: "image/" + format,
		Bytes: len(prepared.Variants[model.MediaCard]), Width: cardW, Height: cardH,
	}

	return prepared, nil
}

func encodeVariant(src image.Image, side int) ([]byte, int, int, error) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if long := max(w, h); long > side {
		w, h = max(1, w*side/long), max(1, h*side/long)
	}

	canvas := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	xdraw.CatmullRom.Scale(canvas, canvas.Bounds(), src, b, xdraw.Over, nil)

	var out bytes.Buffer
	if err := jpeg.Encode(&out, canvas, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return nil, 0, 0, err
	}

	return out.Bytes(), w, h, nil
}

// Temp file, fsync, atomic rename: no reader sees half a photo.
func (s *Store) Write(p model.PreparedMedia) error {
	dir := s.path(p.Object.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	for name, data := range p.Variants {
		if err := writeAtomic(filepath.Join(dir, name+".jpg"), data); err != nil {
			return err
		}
	}

	return syncDir(dir)
}

func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".upload-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}

	return os.Rename(tmp.Name(), path)
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

func (s *Store) Open(id, variant string) (io.ReadSeekCloser, error) {
	if _, ok := mediaVariants[variant]; !ok || !mediaIDPattern.MatchString(id) {
		return nil, model.ErrMediaNotFound
	}
	f, err := os.Open(filepath.Join(s.path(id), variant+".jpg"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, model.ErrMediaNotFound
	}
	return f, err
}

func (s *Store) Remove(id string) error {
	if !mediaIDPattern.MatchString(id) {
		return fmt.Errorf("refusing to remove media %q", id)
	}
	return os.RemoveAll(s.path(id))
}

func (s *Store) Writable() error {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir, ".ready-*")
	if err != nil {
		return err
	}
	f.Close()
	return os.Remove(f.Name())
}

func (s *Store) path(id string) string { return filepath.Join(s.dir, id[:2], id) }

var _ model.MediaFiles = (*Store)(nil)
