package usecase

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/repository"
	"gorm.io/gorm"
)

const (
	MaxOptionsPerGroup     = 20
	MaxOptionGroupsPerMenu = 20
)

func hasDuplicate(ids []string) bool {
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if _, dup := seen[id]; dup {
			return true
		}
		seen[id] = struct{}{}
	}
	return false
}

type CatalogAdminUseCase struct {
	CatalogAdminRepository *repository.CatalogAdminRepository
}

func NewCatalogAdminUseCase(r *repository.CatalogAdminRepository) *CatalogAdminUseCase {
	return &CatalogAdminUseCase{CatalogAdminRepository: r}
}

// New row arrives as version 1 or 0; an existing one must quote the version it saw.
func (s *CatalogAdminUseCase) nextVersion(tx *gorm.DB, table, id string, claimed int64) (int64, error) {
	current, err := s.CatalogAdminRepository.CurrentVersion(tx, table, id)
	if err != nil {
		return 0, err
	}
	if current == 0 {
		if claimed > 1 {
			return 0, model.ErrVersionConflict
		}
		return 1, nil
	}
	if claimed != current {
		return 0, model.ErrVersionConflict
	}
	return current + 1, nil
}

func (s *CatalogAdminUseCase) UpsertCategory(tx *gorm.DB, category entity.MenuCategory) (result entity.MenuCategory, err error) {
	if category.ID == "" || category.Name == "" || category.DisplayOrder < 0 {
		return result, model.ErrInvalidCatalog
	}
	err = func() error {
		version, err := s.nextVersion(tx, "menu_categories", category.ID, category.Version)
		if err != nil {
			return err
		}
		category.Version = version
		if err := s.CatalogAdminRepository.UpsertCategory(tx, category); err != nil {
			return err
		}
		result = category
		return nil
	}()
	return result, err
}

func (s *CatalogAdminUseCase) UpsertWorkGroup(tx *gorm.DB, group entity.WorkGroup) (result entity.WorkGroup, err error) {
	if group.ID == "" || group.Name == "" {
		return result, model.ErrInvalidCatalog
	}
	err = func() error {
		version, err := s.nextVersion(tx, "work_groups", group.ID, group.Version)
		if err != nil {
			return err
		}
		group.Version = version
		if err := s.CatalogAdminRepository.UpsertWorkGroup(tx, group); err != nil {
			return err
		}
		result = group
		return nil
	}()
	return result, err
}

// Never touches availability: sold-out is a floor decision, a price edit must not undo it.
func (s *CatalogAdminUseCase) UpsertMenuItem(tx *gorm.DB, item entity.MenuItemView) (result entity.MenuItemView, err error) {
	if item.ID == "" || item.Name == "" || item.PriceRp < 0 || item.CategoryID == "" || item.WorkGroupID == "" ||
		item.DisplayOrder < 0 || utf8.RuneCountInString(item.Name) > 100 || utf8.RuneCountInString(item.Description) > 500 ||
		len(item.OptionGroupIDs) > MaxOptionGroupsPerMenu || hasDuplicate(item.OptionGroupIDs) {
		return result, model.ErrInvalidCatalog
	}

	err = func() error {
		existing, err := s.CatalogAdminRepository.LockMenuItem(tx, item.ID)
		if err != nil {
			return err
		}
		if item.MediaID != "" {
			if ok, err := s.CatalogAdminRepository.MediaExists(tx, item.MediaID); err != nil {
				return err
			} else if !ok {
				return model.ErrInvalidCatalog
			}
		}

		version, err := s.nextVersion(tx, "menu_items", item.ID, item.Version)
		if err != nil {
			return err
		}
		item.Version = version
		item.Available = existing == nil || existing.Available
		if err := s.CatalogAdminRepository.UpsertMenuItem(tx, item); err != nil {
			return err
		}
		result = item
		return nil
	}()
	return result, err
}

func (s *CatalogAdminUseCase) UpsertOptionGroup(tx *gorm.DB, group entity.OptionGroup) (result entity.OptionGroup, err error) {
	if group.ID == "" || group.Name == "" || group.Min < 0 || group.Max < group.Min || group.Max <= 0 ||
		utf8.RuneCountInString(group.Name) > 100 || len(group.Options) > MaxOptionsPerGroup {
		return result, model.ErrInvalidCatalog
	}
	ids := make([]string, 0, len(group.Options))
	for _, option := range group.Options {
		if option.ID == "" || option.Name == "" || option.PriceRp < 0 || utf8.RuneCountInString(option.Name) > 100 {
			return result, model.ErrInvalidCatalog
		}
		ids = append(ids, option.ID)
	}
	if hasDuplicate(ids) {
		return result, model.ErrInvalidCatalog
	}

	err = func() error {
		version, err := s.nextVersion(tx, "option_groups", group.ID, group.Version)
		if err != nil {
			return err
		}
		group.Version = version
		if err := s.CatalogAdminRepository.UpsertOptionGroup(tx, group); err != nil {
			return err
		}
		result = group
		return nil
	}()
	return result, err
}

func newTableToken() (string, error) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

func newTableID() (string, error) {
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return "table-" + hex.EncodeToString(raw), nil
}

// Stores only the QR token fingerprint: a leaked dump must not yield a working table QR.
func (s *CatalogAdminUseCase) UpsertTable(tx *gorm.DB, table entity.Table, active *bool) (result entity.Table, err error) {
	table.Name = strings.TrimSpace(table.Name)
	if table.Name == "" {
		return result, model.ErrInvalidCatalog
	}

	err = func() error {
		var existing *entity.Table
		if table.ID != "" {
			if existing, err = s.CatalogAdminRepository.LockTable(tx, table.ID); err != nil {
				return err
			}
		}
		creating := existing == nil

		if creating {
			if table.ID == "" {
				if table.ID, err = newTableID(); err != nil {
					return err
				}
			}
			if table.Code == "" {
				if table.Code, err = newTableToken(); err != nil {
					return err
				}
			}

			if active == nil {
				on := true
				active = &on
			}
			table.Version = 0
		} else {
			if table.Code == "" {
				table.Code = existing.Code
			}
			if active == nil {
				kept := existing.Active
				active = &kept
			}
		}

		table.Active = *active
		version, err := s.nextVersion(tx, "cafe_tables", table.ID, table.Version)
		if err != nil {
			return err
		}
		table.Version = version
		var hash []byte
		if table.Code != "" {
			hash = HashToken(table.Code)
		}
		if err := s.CatalogAdminRepository.UpsertTable(tx, table, hash); err != nil {
			return err
		}
		result = table
		return nil
	}()
	return result, err
}

func (s *CatalogAdminUseCase) SetAvailability(tx *gorm.DB, menuID string, available bool, expectedVersion int64) (result entity.MenuItemView, err error) {
	if menuID == "" {
		return result, model.ErrInvalidCatalog
	}

	err = func() error {
		item, err := s.CatalogAdminRepository.LockMenuItem(tx, menuID)
		if err != nil {
			return err
		}
		if item == nil {
			return model.ErrInvalidCatalog
		}
		if item.Version != expectedVersion {
			return model.ErrVersionConflict
		}

		item.Available = available
		item.Version++
		if err := s.CatalogAdminRepository.SetMenuAvailability(tx, menuID, available, item.Version); err != nil {
			return err
		}
		result = *item
		return nil
	}()
	return result, err
}

func (s *CatalogAdminUseCase) SetActive(tx *gorm.DB, menuID string, active bool, expectedVersion int64) (result entity.MenuItemView, err error) {
	if menuID == "" {
		return result, model.ErrInvalidCatalog
	}

	err = func() error {
		item, err := s.CatalogAdminRepository.LockMenuItem(tx, menuID)
		if err != nil {
			return err
		}
		if item == nil {
			return model.ErrInvalidCatalog
		}
		if item.Version != expectedVersion {
			return model.ErrVersionConflict
		}

		item.Active = active
		item.Version++
		if err := s.CatalogAdminRepository.SetMenuActive(tx, menuID, active, item.Version); err != nil {
			return err
		}
		result = *item
		return nil
	}()
	return result, err
}

func (s *CatalogAdminUseCase) CopyOptionGroup(tx *gorm.DB, sourceID, newID, name string) (result entity.OptionGroup, err error) {
	if sourceID == "" || newID == "" || sourceID == newID {
		return result, model.ErrInvalidCatalog
	}

	err = func() error {
		source, err := s.CatalogAdminRepository.OptionGroup(tx, sourceID)
		if err != nil {
			return err
		}
		if source == nil {
			return model.ErrInvalidCatalog
		}
		clone := *source
		clone.ID, clone.Version = newID, 0

		if name != "" {
			clone.Name = name
		}
		clone.Options = make([]entity.Option, len(source.Options))
		for i, option := range source.Options {
			option.ID = fmt.Sprintf("%s-%d", newID, i+1)
			clone.Options[i] = option
		}
		result, err = s.UpsertOptionGroup(tx, clone)
		return err
	}()
	return result, err
}

func (s *CatalogAdminUseCase) SetTableActive(tx *gorm.DB, tableID string, active bool, expectedVersion int64) (result entity.Table, err error) {
	if tableID == "" {
		return result, model.ErrInvalidCatalog
	}

	err = func() error {
		table, err := s.CatalogAdminRepository.LockTable(tx, tableID)
		if err != nil {
			return err
		}
		if table == nil {
			return model.ErrInvalidCatalog
		}
		if table.Version != expectedVersion {
			return model.ErrVersionConflict
		}
		table.Active, table.Version = active, table.Version+1
		if err := s.CatalogAdminRepository.SetTableActive(tx, tableID, active, table.Version); err != nil {
			return err
		}
		result = *table
		return nil
	}()
	return result, err
}

// Open customer sessions carry their own cookie and keep working.
func (s *CatalogAdminUseCase) RegenerateTableQR(tx *gorm.DB, tableID string, expectedVersion int64) (result entity.Table, err error) {
	if tableID == "" {
		return result, model.ErrInvalidCatalog
	}

	err = func() error {
		table, err := s.CatalogAdminRepository.LockTable(tx, tableID)
		if err != nil {
			return err
		}
		if table == nil {
			return model.ErrInvalidCatalog
		}
		if table.Version != expectedVersion {
			return model.ErrVersionConflict
		}

		raw, err := newTableToken()
		if err != nil {
			return err
		}
		table.Code, table.Version = raw, table.Version+1
		if err := s.CatalogAdminRepository.ReplaceTableToken(tx, tableID, table.Code, HashToken(table.Code), table.Version); err != nil {
			return err
		}
		result = *table
		return nil
	}()
	return result, err
}
