package usecase

import (
	"context"

	"github.com/go-playground/validator/v10"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/repository"
	"gorm.io/gorm"
)

// CatalogUseCase: the guest catalog, the admin lists and table lookups. Reads only, never locks.
type CatalogUseCase struct {
	DB                *gorm.DB
	Log               *logrus.Logger
	Validate          *validator.Validate
	CatalogRepository *repository.CatalogRepository
}

func NewCatalogUseCase(db *gorm.DB, logger *logrus.Logger, validate *validator.Validate, r *repository.CatalogRepository) *CatalogUseCase {
	return &CatalogUseCase{DB: db, Log: logger, Validate: validate, CatalogRepository: r}
}

func (c *CatalogUseCase) fail(err error, detail string) error {
	c.Log.WithError(err).Error(detail)
	return model.ProblemInternal("Kesalahan server", detail)
}

func withURLs(items []entity.MenuItemView) []entity.MenuItemView {
	for i := range items {
		if items[i].MediaID != "" {
			items[i].ImageURL = model.MediaURL(items[i].MediaID, model.MediaCard)
			items[i].ThumbURL = model.MediaURL(items[i].MediaID, model.MediaThumb)
		}
	}
	return items
}

func (c *CatalogUseCase) List(ctx context.Context) (*model.CatalogResponse, error) {
	tx := c.DB.WithContext(ctx)
	cats, err := c.CatalogRepository.Categories(tx, false)
	if err != nil {
		return nil, c.fail(err, "Katalog tidak dapat dibaca.")
	}
	items, err := c.CatalogRepository.MenuItems(tx, false)
	if err != nil {
		return nil, c.fail(err, "Katalog tidak dapat dibaca.")
	}
	groups, err := c.CatalogRepository.OptionGroups(tx, false)
	if err != nil {
		return nil, c.fail(err, "Katalog tidak dapat dibaca.")
	}
	return &model.CatalogResponse{Categories: cats, Items: withURLs(items), OptionGroups: groups}, nil
}

func (c *CatalogUseCase) AdminCategories(ctx context.Context) ([]entity.MenuCategory, error) {
	out, err := c.CatalogRepository.Categories(c.DB.WithContext(ctx), true)
	if err != nil {
		return nil, c.fail(err, "Daftar kategori tidak dapat dibaca.")
	}
	return out, nil
}

func (c *CatalogUseCase) AdminWorkGroups(ctx context.Context) ([]entity.WorkGroup, error) {
	out, err := c.CatalogRepository.WorkGroups(c.DB.WithContext(ctx))
	if err != nil {
		return nil, c.fail(err, "Daftar grup kerja tidak dapat dibaca.")
	}
	return out, nil
}

func (c *CatalogUseCase) AdminMenuItems(ctx context.Context) ([]entity.MenuItemView, error) {
	out, err := c.CatalogRepository.MenuItems(c.DB.WithContext(ctx), true)
	if err != nil {
		return nil, c.fail(err, "Daftar menu tidak dapat dibaca.")
	}
	return withURLs(out), nil
}

func (c *CatalogUseCase) AdminOptionGroups(ctx context.Context) ([]entity.OptionGroup, error) {
	out, err := c.CatalogRepository.OptionGroups(c.DB.WithContext(ctx), true)
	if err != nil {
		return nil, c.fail(err, "Daftar grup opsi tidak dapat dibaca.")
	}
	return out, nil
}

// TableByToken: an inactive or unknown table is reported missing, so a retired QR stops at once.
func (c *CatalogUseCase) TableByToken(ctx context.Context, token string) (*entity.Table, error) {
	if token == "" {
		return nil, model.ProblemTableNotFound()
	}
	t, err := c.CatalogRepository.TableByToken(c.DB.WithContext(ctx), HashToken(token))
	if err != nil {
		return nil, c.fail(err, "Meja tidak dapat dibaca.")
	}
	if t == nil || !t.Active {
		return nil, model.ProblemTableNotFound()
	}
	return t, nil
}

func (c *CatalogUseCase) Tables(ctx context.Context) ([]entity.Table, error) {
	out, err := c.CatalogRepository.Tables(c.DB.WithContext(ctx))
	if err != nil {
		return nil, c.fail(err, "Daftar meja tidak dapat dibaca.")
	}
	return out, nil
}
