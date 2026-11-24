package usecase

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/repository"
	"gorm.io/gorm"
)

type MediaUseCase struct {
	DB              *gorm.DB
	Log             *logrus.Logger
	Validate        *validator.Validate
	Files           model.MediaFiles
	MediaRepository *repository.MediaRepository
}

func NewMediaUseCase(db *gorm.DB, logger *logrus.Logger, validate *validator.Validate, files model.MediaFiles, r *repository.MediaRepository) *MediaUseCase {
	return &MediaUseCase{DB: db, Log: logger, Validate: validate, Files: files, MediaRepository: r}
}

// Upload decodes outside the transaction (CPU heavy), then writes the row and the
// files together: a failed write rolls the row back; a concurrent collection of the
// same hash is serialised by the row lock.
func (c *MediaUseCase) Upload(ctx context.Context, r io.Reader) (*model.UploadMediaResponse, error) {
	prepared, err := c.Files.Prepare(r)
	if err != nil {
		return nil, c.mapErr(err)
	}
	if err := c.saveWithFiles(ctx, prepared); err != nil {
		return nil, c.mapErr(err)
	}
	return c.response(prepared.Object), nil
}

// saveWithFiles writes the media row and its files in one transaction.
func (c *MediaUseCase) saveWithFiles(ctx context.Context, p model.PreparedMedia) error {
	tx := c.DB.WithContext(ctx).Begin()
	defer tx.Rollback()
	if err := c.MediaRepository.Save(tx, p.Object); err != nil {
		return err
	}
	if err := c.Files.Write(p); err != nil {
		return err
	}
	return tx.Commit().Error
}

func (c *MediaUseCase) response(o entity.MediaObjectView) *model.UploadMediaResponse {
	return &model.UploadMediaResponse{Media: o, ImageURL: model.MediaURL(o.ID, model.MediaCard), ThumbURL: model.MediaURL(o.ID, model.MediaThumb)}
}

func (c *MediaUseCase) mapErr(err error) error {
	var tooLarge *http.MaxBytesError
	switch {
	case errors.Is(err, model.ErrMediaTooLarge), errors.As(err, &tooLarge):
		return model.ProblemMediaTooLarge()
	case errors.Is(err, model.ErrMediaUnsupported):
		return model.ProblemMediaUnsupported()
	}
	c.Log.WithError(err).Error("media upload failed")
	return model.ProblemInternal("Kesalahan server", "Foto tidak dapat disimpan.")
}

func (c *MediaUseCase) Open(id, variant string) (io.ReadSeekCloser, error) {
	return c.Files.Open(id, variant)
}

func (c *MediaUseCase) Writable() error { return c.Files.Writable() }

// Collect removes detached and abandoned photos past retention. Files go inside the
// transaction that deletes the rows, so a failure leaves both.
func (c *MediaUseCase) Collect(ctx context.Context, now time.Time) (int, error) {
	tx := c.DB.WithContext(ctx).Begin()
	defer tx.Rollback()
	ids, err := c.MediaRepository.Expire(tx, now.Add(-model.MediaOrphanRetention), now.Add(-model.MediaStagedRetention))
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		if err := c.Files.Remove(id); err != nil {
			return 0, err
		}
	}
	return len(ids), tx.Commit().Error
}
