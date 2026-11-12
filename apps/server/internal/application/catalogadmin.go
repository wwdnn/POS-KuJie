package application

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/thekujie/server/internal/domain"
)

var (
	ErrInvalidCatalog  = errors.New("invalid catalog change")
	ErrVersionConflict = errors.New("version conflict")
)

// CatalogAdminRepository writes the menu. Every upsert carries the version the
// editor saw, so two admins editing the same item from different tablets
// cannot silently overwrite each other.
type CatalogAdminRepository interface {
	CurrentVersion(ctx context.Context, table, id string) (int64, error)
	UpsertCategory(ctx context.Context, category domain.MenuCategory) error
	UpsertWorkGroup(ctx context.Context, group domain.WorkGroup) error
	UpsertMenuItem(ctx context.Context, item domain.MenuItem) error
	UpsertOptionGroup(ctx context.Context, group domain.OptionGroup) error
	UpsertTable(ctx context.Context, table domain.Table, tokenHash []byte) error
	LockTable(ctx context.Context, tableID string) (*domain.Table, error)
	SetTableActive(ctx context.Context, tableID string, active bool, version int64) error
	ReplaceTableToken(ctx context.Context, tableID, token string, hash []byte, version int64) error
	LockMenuItem(ctx context.Context, menuID string) (*domain.MenuItem, error)
	MediaExists(ctx context.Context, id string) (bool, error)
	SetMenuAvailability(ctx context.Context, menuID string, available bool, version int64) error
	SetMenuActive(ctx context.Context, menuID string, active bool, version int64) error
	OptionGroup(ctx context.Context, id string) (*domain.OptionGroup, error)
}

// Limits keep checkout validation at most 50 lines x 20 options.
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

type CatalogAdminService struct {
	transactions TransactionRunner
	repository   CatalogAdminRepository
}

func NewCatalogAdminService(transactions TransactionRunner, repository CatalogAdminRepository) *CatalogAdminService {
	return &CatalogAdminService{transactions: transactions, repository: repository}
}

// nextVersion rejects an edit written against a stale read. A new row must
// arrive as version 1 or 0; an existing one must quote the version it saw.
func (s *CatalogAdminService) nextVersion(ctx context.Context, table, id string, claimed int64) (int64, error) {
	current, err := s.repository.CurrentVersion(ctx, table, id)
	if err != nil {
		return 0, err
	}
	if current == 0 {
		if claimed > 1 {
			return 0, ErrVersionConflict
		}
		return 1, nil
	}
	if claimed != current {
		return 0, ErrVersionConflict
	}
	return current + 1, nil
}

func (s *CatalogAdminService) UpsertCategory(ctx context.Context, category domain.MenuCategory) (result domain.MenuCategory, err error) {
	if category.ID == "" || category.Name == "" || category.DisplayOrder < 0 {
		return result, ErrInvalidCatalog
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		version, err := s.nextVersion(ctx, "menu_categories", category.ID, category.Version)
		if err != nil {
			return err
		}
		category.Version = version
		if err := s.repository.UpsertCategory(ctx, category); err != nil {
			return err
		}
		result = category
		return nil
	})
	return result, err
}

func (s *CatalogAdminService) UpsertWorkGroup(ctx context.Context, group domain.WorkGroup) (result domain.WorkGroup, err error) {
	if group.ID == "" || group.Name == "" {
		return result, ErrInvalidCatalog
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		version, err := s.nextVersion(ctx, "work_groups", group.ID, group.Version)
		if err != nil {
			return err
		}
		group.Version = version
		if err := s.repository.UpsertWorkGroup(ctx, group); err != nil {
			return err
		}
		result = group
		return nil
	})
	return result, err
}

// UpsertMenuItem never changes availability. Sold-out is a floor decision made
// during service; letting a price edit silently put an item back on sale would
// have guests ordering food the kitchen already ran out of.
func (s *CatalogAdminService) UpsertMenuItem(ctx context.Context, item domain.MenuItem) (result domain.MenuItem, err error) {
	if item.ID == "" || item.Name == "" || item.PriceRp < 0 || item.CategoryID == "" || item.WorkGroupID == "" ||
		item.DisplayOrder < 0 || utf8.RuneCountInString(item.Name) > 100 || utf8.RuneCountInString(item.Description) > 500 ||
		len(item.OptionGroupIDs) > MaxOptionGroupsPerMenu || hasDuplicate(item.OptionGroupIDs) {
		return result, ErrInvalidCatalog
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		existing, err := s.repository.LockMenuItem(ctx, item.ID)
		if err != nil {
			return err
		}
		if item.MediaID != "" {
			if ok, err := s.repository.MediaExists(ctx, item.MediaID); err != nil {
				return err
			} else if !ok {
				return ErrInvalidCatalog
			}
		}
		version, err := s.nextVersion(ctx, "menu_items", item.ID, item.Version)
		if err != nil {
			return err
		}
		item.Version = version
		item.Available = existing == nil || existing.Available
		if err := s.repository.UpsertMenuItem(ctx, item); err != nil {
			return err
		}
		result = item
		return nil
	})
	return result, err
}

func (s *CatalogAdminService) UpsertOptionGroup(ctx context.Context, group domain.OptionGroup) (result domain.OptionGroup, err error) {
	if group.ID == "" || group.Name == "" || group.Min < 0 || group.Max < group.Min || group.Max <= 0 ||
		utf8.RuneCountInString(group.Name) > 100 || len(group.Options) > MaxOptionsPerGroup {
		return result, ErrInvalidCatalog
	}
	ids := make([]string, 0, len(group.Options))
	for _, option := range group.Options {
		if option.ID == "" || option.Name == "" || option.PriceRp < 0 || utf8.RuneCountInString(option.Name) > 100 {
			return result, ErrInvalidCatalog
		}
		ids = append(ids, option.ID)
	}
	if hasDuplicate(ids) {
		return result, ErrInvalidCatalog
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		version, err := s.nextVersion(ctx, "option_groups", group.ID, group.Version)
		if err != nil {
			return err
		}
		group.Version = version
		if err := s.repository.UpsertOptionGroup(ctx, group); err != nil {
			return err
		}
		result = group
		return nil
	})
	return result, err
}

// newTableToken mints the 48-hex QR token shared by create and regenerate.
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

// UpsertTable stores only the fingerprint of the QR token: a leaked database
// dump must not hand someone a working table QR. An empty id creates a table
// with a server-generated id and token; an empty code on update keeps the
// printed QR valid (renaming a table must not reprint it). A nil active keeps
// the current flag on update and defaults to true on create.
func (s *CatalogAdminService) UpsertTable(ctx context.Context, table domain.Table, active *bool) (result domain.Table, err error) {
	table.Name = strings.TrimSpace(table.Name)
	if table.Name == "" {
		return result, ErrInvalidCatalog
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		var existing *domain.Table
		if table.ID != "" {
			if existing, err = s.repository.LockTable(ctx, table.ID); err != nil {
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
			table.Version = 0 // create ignores any client-sent version
		} else {
			if table.Code == "" {
				table.Code = existing.Code // rename must not reprint the QR
			}
			if active == nil {
				kept := existing.Active
				active = &kept
			}
		}
		table.Active = *active
		version, err := s.nextVersion(ctx, "cafe_tables", table.ID, table.Version)
		if err != nil {
			return err
		}
		table.Version = version
		var hash []byte
		if table.Code != "" {
			hash = HashToken(table.Code)
		}
		if err := s.repository.UpsertTable(ctx, table, hash); err != nil {
			return err
		}
		result = table
		return nil
	})
	return result, err
}

func (s *CatalogAdminService) SetAvailability(ctx context.Context, menuID string, available bool, expectedVersion int64) (result domain.MenuItem, err error) {
	if menuID == "" {
		return result, ErrInvalidCatalog
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		item, err := s.repository.LockMenuItem(ctx, menuID)
		if err != nil {
			return err
		}
		if item == nil {
			return ErrInvalidCatalog
		}
		if item.Version != expectedVersion {
			return ErrVersionConflict
		}
		item.Available = available
		item.Version++
		if err := s.repository.SetMenuAvailability(ctx, menuID, available, item.Version); err != nil {
			return err
		}
		result = *item
		return nil
	})
	return result, err
}

// SetActive switches a menu on or off (FR88). Active is separate from sold-out:
// an inactive menu leaves the guest catalog, history keeps its snapshot.
func (s *CatalogAdminService) SetActive(ctx context.Context, menuID string, active bool, expectedVersion int64) (result domain.MenuItem, err error) {
	if menuID == "" {
		return result, ErrInvalidCatalog
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		item, err := s.repository.LockMenuItem(ctx, menuID)
		if err != nil {
			return err
		}
		if item == nil {
			return ErrInvalidCatalog
		}
		if item.Version != expectedVersion {
			return ErrVersionConflict
		}
		item.Active = active
		item.Version++
		if err := s.repository.SetMenuActive(ctx, menuID, active, item.Version); err != nil {
			return err
		}
		result = *item
		return nil
	})
	return result, err
}

// CopyOptionGroup clones a group under a new id so one menu can get different
// rules without silently overriding the shared group (FR109). Options get
// derived ids because option ids are global.
func (s *CatalogAdminService) CopyOptionGroup(ctx context.Context, sourceID, newID, name string) (result domain.OptionGroup, err error) {
	if sourceID == "" || newID == "" || sourceID == newID {
		return result, ErrInvalidCatalog
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		source, err := s.repository.OptionGroup(ctx, sourceID)
		if err != nil {
			return err
		}
		if source == nil {
			return ErrInvalidCatalog
		}
		clone := *source
		clone.ID, clone.Version = newID, 0
		if name != "" {
			clone.Name = name
		}
		clone.Options = make([]domain.Option, len(source.Options))
		for i, option := range source.Options {
			option.ID = fmt.Sprintf("%s-%d", newID, i+1)
			clone.Options[i] = option
		}
		result, err = s.UpsertOptionGroup(ctx, clone)
		return err
	})
	return result, err
}

// SetTableActive switches a table QR on or off (FR120). An inactive table is refused by
// the guest lookup and by session creation. O(1): one row lock by primary key.
func (s *CatalogAdminService) SetTableActive(ctx context.Context, tableID string, active bool, expectedVersion int64) (result domain.Table, err error) {
	if tableID == "" {
		return result, ErrInvalidCatalog
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		table, err := s.repository.LockTable(ctx, tableID)
		if err != nil {
			return err
		}
		if table == nil {
			return ErrInvalidCatalog
		}
		if table.Version != expectedVersion {
			return ErrVersionConflict
		}
		table.Active, table.Version = active, table.Version+1
		if err := s.repository.SetTableActive(ctx, tableID, active, table.Version); err != nil {
			return err
		}
		result = *table
		return nil
	})
	return result, err
}

// RegenerateTableQR swaps the token: the old QR stops resolving at once because lookup is
// by the hash of the current token only. Open customer sessions keep working (they carry
// their own cookie), so a guest mid-order is not thrown out.
func (s *CatalogAdminService) RegenerateTableQR(ctx context.Context, tableID string, expectedVersion int64) (result domain.Table, err error) {
	if tableID == "" {
		return result, ErrInvalidCatalog
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		table, err := s.repository.LockTable(ctx, tableID)
		if err != nil {
			return err
		}
		if table == nil {
			return ErrInvalidCatalog
		}
		if table.Version != expectedVersion {
			return ErrVersionConflict
		}
		raw, err := newTableToken()
		if err != nil {
			return err
		}
		table.Code, table.Version = raw, table.Version+1
		if err := s.repository.ReplaceTableToken(ctx, tableID, table.Code, HashToken(table.Code), table.Version); err != nil {
			return err
		}
		result = *table
		return nil
	})
	return result, err
}
