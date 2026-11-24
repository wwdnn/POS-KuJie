package model

import (
	"errors"
	"io"
	"time"

	"github.com/thekujie/server/internal/entity"
)

const (
	MediaThumb = "thumb"
	MediaCard  = "card"

	// MaxMediaBytes is the upload limit from tech-spec section 8.
	MaxMediaBytes = 2 << 20

	// A detached photo stays recoverable for a week; an upload nobody attached is junk after a day.
	MediaOrphanRetention = 7 * 24 * time.Hour
	MediaStagedRetention = 24 * time.Hour
)

var (
	ErrMediaUnsupported = errors.New("media is not a decodable JPEG, PNG or WebP")
	ErrMediaTooLarge    = errors.New("media exceeds size or dimension limit")
	ErrMediaNotFound    = errors.New("media not found")
)

// MediaURL is the immutable address of one variant (content hash id: cacheable forever).
func MediaURL(id, variant string) string { return "/media/" + id + "/" + variant + ".jpg" }

// PreparedMedia is a validated, re-encoded upload held in memory.
type PreparedMedia struct {
	Object   entity.MediaObjectView
	Variants map[string][]byte
}

// MediaFiles is the gateway boundary (disk).
type MediaFiles interface {
	Prepare(io.Reader) (PreparedMedia, error)
	Write(PreparedMedia) error
	Open(id, variant string) (io.ReadSeekCloser, error)
	Remove(id string) error
	Writable() error
}

type UploadMediaResponse struct {
	Media    entity.MediaObjectView `json:"media"`
	ImageURL string                 `json:"image_url"`
	ThumbURL string                 `json:"thumb_url"`
}

func ProblemMediaTooLarge() *Problem {
	return NewProblem(413, "MEDIA_TOO_LARGE", "Foto terlalu besar", "Maksimal 2 MiB dan 4096 piksel.")
}

func ProblemMediaUnsupported() *Problem {
	return NewProblem(415, "MEDIA_UNSUPPORTED", "Format tidak didukung", "Gunakan JPEG, PNG, atau WebP yang valid.")
}

// MaxMultipartBytes is the body cap of an upload route: the photo plus multipart framing.
const MaxMultipartBytes = MaxMediaBytes + 64<<10
