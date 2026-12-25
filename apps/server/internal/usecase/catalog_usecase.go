package usecase

import (
	"context"
	"encoding/hex"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/gateway/cache"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/repository"
	"gorm.io/gorm"
)

type CatalogUseCase struct {
	DB                *gorm.DB
	Log               *logrus.Logger
	Validate          *validator.Validate
	CatalogRepository *repository.CatalogRepository
	Cache             *cache.Cache
}

func NewCatalogUseCase(db *gorm.DB, logger *logrus.Logger, validate *validator.Validate, r *repository.CatalogRepository, kv *cache.Cache) *CatalogUseCase {
	return &CatalogUseCase{DB: db, Log: logger, Validate: validate, CatalogRepository: r, Cache: kv}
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

const (
	keyCatalog   = "kujie:v1:catalog"
	ttlCatalog   = 5 * time.Minute
	ttlTableCtx  = 2 * time.Minute
	keyTablePre  = "kujie:v1:table:"
	keyTableByID = "kujie:v1:tableid:"
)

func (c *CatalogUseCase) List(ctx context.Context) (*model.CatalogResponse, error) {
	return cache.Load(ctx, c.Cache, keyCatalog, ttlCatalog, func() (*model.CatalogResponse, error) { return c.readCatalog(ctx) })
}

// Refresh rewrites the guest catalog key after a catalog write commits.
func (c *CatalogUseCase) Refresh(ctx context.Context) {
	if c.Cache == nil {
		return
	}
	out, err := c.readCatalog(ctx)
	if err == nil {
		err = c.Cache.Set(ctx, keyCatalog, out, ttlCatalog)
	}
	if err != nil {
		c.Log.WithError(err).Warn("catalog cache refresh failed")
	}
}

// RefreshTables rewrites every table key; a regenerated QR token deletes its old key at once.
func (c *CatalogUseCase) RefreshTables(ctx context.Context) {
	if c.Cache == nil {
		return
	}
	rows, err := c.CatalogRepository.TableTokens(c.DB.WithContext(ctx))
	if err != nil {
		c.Log.WithError(err).Warn("table cache refresh failed")
		return
	}
	for _, r := range rows {
		key, idKey := keyTablePre+hex.EncodeToString(r.Hash), keyTableByID+r.Table.ID
		if old := c.Cache.GetString(ctx, idKey); old != "" && old != key {
			_ = c.Cache.Del(ctx, old)
		}
		if err := c.Cache.Set(ctx, key, r.Table, ttlTableCtx); err != nil {
			c.Log.WithError(err).Warn("table cache set failed")
		}
		_ = c.Cache.SetString(ctx, idKey, key, 24*time.Hour)
	}
}

func (c *CatalogUseCase) readCatalog(ctx context.Context) (*model.CatalogResponse, error) {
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

func (c *CatalogUseCase) TableByToken(ctx context.Context, token string) (*entity.Table, error) {
	if token == "" {
		return nil, model.ProblemTableNotFound()
	}
	hash := HashToken(token)
	key := keyTablePre + hex.EncodeToString(hash)
	t, err := cache.Load(ctx, c.Cache, key, ttlTableCtx, func() (*entity.Table, error) {
		t, err := c.CatalogRepository.TableByToken(c.DB.WithContext(ctx), hash)
		if t != nil {
			_ = c.Cache.SetString(ctx, keyTableByID+t.ID, key, 24*time.Hour)
		}
		return t, err
	})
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
