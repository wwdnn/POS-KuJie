package application

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/thekujie/server/internal/domain"
)

const (
	MediaThumb = "thumb"
	MediaCard  = "card"

	// MaxMediaBytes is the upload limit from tech-spec section 8.
	MaxMediaBytes = 2 << 20

	// A detached photo stays recoverable for a week; an upload nobody attached
	// is junk after a day.
	MediaOrphanRetention = 7 * 24 * time.Hour
	MediaStagedRetention = 24 * time.Hour
)

var (
	ErrMediaUnsupported = errors.New("media is not a decodable JPEG, PNG or WebP")
	ErrMediaTooLarge    = errors.New("media exceeds size or dimension limit")
	ErrMediaNotFound    = errors.New("media not found")
)

// MediaURL is the immutable address of one variant. The id is a content hash,
// so the URL never changes meaning and can be cached forever.
func MediaURL(id, variant string) string { return "/media/" + id + "/" + variant + ".jpg" }

// PreparedMedia is a validated, re-encoded upload held in memory. Nothing has
// touched the disk or the database yet.
type PreparedMedia struct {
	Object   domain.MediaObject
	Variants map[string][]byte
}

type MediaFiles interface {
	Prepare(io.Reader) (PreparedMedia, error)
	Write(PreparedMedia) error
	Open(id, variant string) (io.ReadSeekCloser, error)
	Remove(id string) error
	Writable() error
}

type MediaRepository interface {
	Save(ctx context.Context, object domain.MediaObject) error
	// Expire deletes rows past retention and returns their ids.
	Expire(ctx context.Context, orphanedBefore, stagedBefore time.Time) ([]string, error)
}

type MediaService struct {
	transactions TransactionRunner
	repository   MediaRepository
	files        MediaFiles
}

func NewMediaService(transactions TransactionRunner, repository MediaRepository, files MediaFiles) *MediaService {
	return &MediaService{transactions: transactions, repository: repository, files: files}
}

// Upload decodes outside the transaction (CPU heavy), then writes the row and
// the files together: a failed write rolls the row back, and a concurrent
// garbage collection of the same hash is serialised by the row lock.
func (s *MediaService) Upload(ctx context.Context, r io.Reader) (domain.MediaObject, error) {
	prepared, err := s.files.Prepare(r)
	if err != nil {
		return domain.MediaObject{}, err
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		if err := s.repository.Save(ctx, prepared.Object); err != nil {
			return err
		}
		return s.files.Write(prepared)
	})
	return prepared.Object, err
}

func (s *MediaService) Open(id, variant string) (io.ReadSeekCloser, error) {
	return s.files.Open(id, variant)
}

func (s *MediaService) Writable() error { return s.files.Writable() }

// Collect removes detached and abandoned photos past retention. Files go
// inside the transaction that deletes the rows, so a failure leaves both.
func (s *MediaService) Collect(ctx context.Context, now time.Time) (removed int, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		ids, err := s.repository.Expire(ctx, now.Add(-MediaOrphanRetention), now.Add(-MediaStagedRetention))
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := s.files.Remove(id); err != nil {
				return err
			}
		}
		removed = len(ids)
		return nil
	})
	return removed, err
}
