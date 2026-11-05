package store

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/thekujie/server/internal/domain"
	"golang.org/x/crypto/bcrypt"
	"sync"
	"time"
)

type attempt struct {
	failures    int
	lockedUntil time.Time
}
type processed struct {
	actor     string
	canonical string
	result    any
}
type MemoryStore struct {
	mu           sync.Mutex
	users        map[string]domain.StaffUser
	tokens       map[string]string
	attempts     map[string]attempt
	sessions     map[string]domain.OperationalSession
	current      string
	categories   map[string]domain.MenuCategory
	workGroups   map[string]domain.WorkGroup
	menus        map[string]domain.MenuItem
	optionGroups map[string]domain.OptionGroup
	tables       map[string]domain.Table
	actions      map[string]processed
}
type Memory = MemoryStore

func NewMemory() *MemoryStore {
	return &MemoryStore{users: map[string]domain.StaffUser{}, tokens: map[string]string{}, attempts: map[string]attempt{}, sessions: map[string]domain.OperationalSession{}, categories: map[string]domain.MenuCategory{}, workGroups: map[string]domain.WorkGroup{}, menus: map[string]domain.MenuItem{}, optionGroups: map[string]domain.OptionGroup{}, tables: map[string]domain.Table{}, actions: map[string]processed{}}
}
func (m *MemoryStore) Ping(ctx context.Context) error { return ctx.Err() }
func (m *MemoryStore) Close() error                   { return nil }
func (m *MemoryStore) AddUser(ctx context.Context, u domain.StaffUser) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if u.Username == "" || u.PasswordHash == "" {
		return ErrInvalid
	}
	m.users[u.Username] = u
	return nil
}
func (m *MemoryStore) Login(ctx context.Context, username, password string, now time.Time) (domain.StaffUser, string, error) {
	if err := ctx.Err(); err != nil {
		return domain.StaffUser{}, "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.attempts[username]
	if now.Before(a.lockedUntil) {
		return domain.StaffUser{}, "", ErrLocked
	}
	u, ok := m.users[username]
	if !ok || !u.Active || bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
		a.failures++
		if a.failures >= 5 {
			a.failures = 0
			a.lockedUntil = now.Add(5 * time.Minute)
		}
		m.attempts[username] = a
		return domain.StaffUser{}, "", ErrInvalid
	}
	delete(m.attempts, username)
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return domain.StaffUser{}, "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	m.tokens[token] = username
	return u, token, nil
}
func (m *MemoryStore) UserByToken(ctx context.Context, token string) (domain.StaffUser, error) {
	if err := ctx.Err(); err != nil {
		return domain.StaffUser{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	name, ok := m.tokens[token]
	if !ok {
		return domain.StaffUser{}, ErrNotFound
	}
	u := m.users[name]
	if !u.Active {
		return domain.StaffUser{}, ErrNotFound
	}
	return u, nil
}
func (m *MemoryStore) Logout(ctx context.Context, token string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.tokens, token)
	return nil
}
func (m *MemoryStore) CurrentSession(ctx context.Context) (domain.OperationalSession, error) {
	if err := ctx.Err(); err != nil {
		return domain.OperationalSession{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current == "" {
		return domain.OperationalSession{Status: domain.NotOpen}, nil
	}
	return m.sessions[m.current], nil
}

func (m *MemoryStore) SessionByID(ctx context.Context, id string) (domain.OperationalSession, error) {
	if err := ctx.Err(); err != nil {
		return domain.OperationalSession{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return domain.OperationalSession{}, ErrNotFound
	}
	return s, nil
}
func (m *MemoryStore) ApplyAction(ctx context.Context, u domain.StaffUser, a Action) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if a.ID == "" || a.Type == "" || len(a.Payload) == 0 || a.OccurredAt.IsZero() {
		return nil, ErrInvalid
	}
	canonicalBytes, _ := json.Marshal(struct {
		Type       string
		Payload    json.RawMessage
		OccurredAt time.Time
	}{a.Type, a.Payload, a.OccurredAt.UTC()})
	canonical := string(canonicalBytes)
	m.mu.Lock()
	defer m.mu.Unlock()
	if old, ok := m.actions[a.ID]; ok {
		if old.actor != u.ID || old.canonical != canonical {
			return nil, ErrIdempotency
		}
		return old.result, nil
	}
	var result any
	var err error
	switch a.Type {
	case "session.open":
		var p struct {
			SessionID        string `json:"session_id"`
			CashAccountID    string `json:"cash_account_id"`
			PhysicalAmountRp int64  `json:"physical_amount_rp"`
			DifferenceReason string `json:"difference_reason"`
		}
		err = json.Unmarshal(a.Payload, &p)
		if err == nil {
			if p.SessionID == "" || p.PhysicalAmountRp < 0 {
				err = ErrInvalid
			} else if m.current != "" {
				err = ErrConflict
			} else if _, exists := m.sessions[p.SessionID]; exists {
				err = ErrConflict
			} else {
				s := domain.OperationalSession{ID: p.SessionID, CashAccountID: p.CashAccountID, PhysicalAmountRp: p.PhysicalAmountRp, DifferenceReason: p.DifferenceReason, Status: domain.ActiveAccepting, OpenedAt: time.Now().UTC(), Version: 1}
				m.sessions[p.SessionID] = s
				m.current = p.SessionID
				result = s
			}
		}
	case "session.stop_orders":
		var p struct {
			SessionID       string `json:"session_id"`
			ExpectedVersion int64  `json:"expected_version"`
		}
		err = json.Unmarshal(a.Payload, &p)
		if err == nil {
			if m.current == "" || m.current != p.SessionID {
				err = ErrNotFound
			} else {
				s := m.sessions[p.SessionID]
				if s.Version != p.ExpectedVersion || s.Status != domain.ActiveAccepting {
					err = ErrConflict
				} else {
					s.Status = domain.StoppedAccepting
					s.Version++
					m.sessions[p.SessionID] = s
					result = s
				}
			}
		}
	case "session.close":
		var p struct {
			SessionID                    string `json:"session_id"`
			FinalCountID                 string `json:"final_count_id"`
			DeclaredPaperEntriesComplete bool   `json:"declared_paper_entries_complete"`
		}
		err = json.Unmarshal(a.Payload, &p)
		if err == nil {
			if m.current == "" || m.current != p.SessionID {
				err = ErrNotFound
			} else if p.FinalCountID == "" {
				err = ErrInvalid
			} else {
				s := m.sessions[p.SessionID]
				if s.Status == domain.Closed {
					result = s // idempotent retry
				} else {
					s.Status = domain.Closed
					s.Version++
					m.sessions[p.SessionID] = s
					m.current = ""
					result = s
				}
			}
		}
	case "catalog.upsert_category":
		var p domain.MenuCategory
		err = json.Unmarshal(a.Payload, &p)
		if err == nil {
			if p.ID == "" || p.Name == "" {
				err = ErrInvalid
			} else {
				p.Version, err = nextVersion(m.categories[p.ID].Version, p.Version)
				if err == nil {
					m.categories[p.ID] = p
					result = p
				}
			}
		}
	case "catalog.upsert_work_group":
		var p domain.WorkGroup
		err = json.Unmarshal(a.Payload, &p)
		if err == nil {
			if p.ID == "" || p.Name == "" {
				err = ErrInvalid
			} else {
				p.Version, err = nextVersion(m.workGroups[p.ID].Version, p.Version)
				if err == nil {
					m.workGroups[p.ID] = p
					result = p
				}
			}
		}
	case "catalog.upsert_menu":
		var p domain.MenuItem
		err = json.Unmarshal(a.Payload, &p)
		if err == nil {
			if p.ID == "" || p.Name == "" || p.PriceRp < 0 || m.categories[p.CategoryID].ID == "" || m.workGroups[p.WorkGroupID].ID == "" {
				err = ErrInvalid
			} else {
				old := m.menus[p.ID]
				p.Version, err = nextVersion(old.Version, p.Version)
				if err == nil {
					if old.ID == "" {
						p.Available = true
					} else {
						p.Available = old.Available
					}
					m.menus[p.ID] = p
					result = p
				}
			}
		}
	case "catalog.upsert_option_group":
		var p domain.OptionGroup
		err = json.Unmarshal(a.Payload, &p)
		if err == nil {
			if p.ID == "" || p.Min < 0 || p.Max < p.Min {
				err = ErrInvalid
			} else {
				for _, o := range p.Options {
					if o.ID == "" || o.PriceRp < 0 {
						err = ErrInvalid
					}
				}
				if err == nil {
					p.Version, err = nextVersion(m.optionGroups[p.ID].Version, p.Version)
					if err == nil {
						for i := range p.Options {
							if p.Options[i].ID == "" {
								continue
							}
							p.Options[i].Active = true
						}
						m.optionGroups[p.ID] = p
						result = p
					}
				}
			}
		}
	case "table.upsert":
		var p domain.Table
		err = json.Unmarshal(a.Payload, &p)
		if err == nil {
			if p.ID == "" || p.Name == "" || p.Code == "" {
				err = ErrInvalid
			} else {
				p.Version, err = nextVersion(m.tables[p.ID].Version, p.Version)
				if err == nil {
					m.tables[p.ID] = p
					result = p
				}
			}
		}
	case "menu.set_availability":
		var p struct {
			MenuID          string `json:"menu_id"`
			Available       *bool  `json:"available"`
			SoldOut         *bool  `json:"sold_out"`
			ExpectedVersion int64  `json:"expected_version"`
		}
		err = json.Unmarshal(a.Payload, &p)
		if err == nil {
			item, ok := m.menus[p.MenuID]
			if !ok {
				err = ErrNotFound
			} else if item.Version != p.ExpectedVersion {
				err = ErrConflict
			} else if p.Available == nil && p.SoldOut == nil {
				err = ErrInvalid
			} else {
				if p.Available != nil {
					item.Available = *p.Available
				} else {
					item.Available = !*p.SoldOut
				}
				item.Version++
				m.menus[p.MenuID] = item
				result = item
			}
		}
	default:
		err = fmt.Errorf("%w: unsupported action", ErrInvalid)
	}
	if err != nil {
		return nil, err
	}
	m.actions[a.ID] = processed{u.ID, canonical, result}
	return result, nil
}
func nextVersion(current, expected int64) (int64, error) {
	if current != expected {
		return 0, ErrConflict
	}
	return current + 1, nil
}

var _ Store = (*MemoryStore)(nil)

type memoryCatalog struct {
	m *MemoryStore
}

func (mc memoryCatalog) Menu(id string) *domain.MenuItem {
	item, ok := mc.m.menus[id]
	if !ok {
		return nil
	}
	return &item
}

func (mc memoryCatalog) Option(menu *domain.MenuItem, optionID string) *domain.OrderOption {
	for _, gid := range menu.OptionGroupIDs {
		g, ok := mc.m.optionGroups[gid]
		if !ok {
			continue
		}
		for _, o := range g.Options {
			if o.ID == optionID && o.Active {
				return &domain.OrderOption{GroupID: g.ID, OptionID: o.ID, Name: o.Name, PriceRp: o.PriceRp}
			}
		}
	}
	return nil
}

func (mc memoryCatalog) Table(id string) *domain.Table {
	t, ok := mc.m.tables[id]
	if !ok {
		return nil
	}
	return &t
}

func (m *MemoryStore) CatalogSnapshot(ctx context.Context) CatalogSnapshot {
	return memoryCatalog{m: m}
}

func (m *MemoryStore) TableByToken(ctx context.Context, token string) (*domain.Table, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tables[token]
	if !ok {
		return nil, ErrNotFound
	}
	return &t, nil
}

func (m *MemoryStore) Catalog(ctx context.Context) ([]domain.MenuCategory, []domain.MenuItem, []domain.OptionGroup) {
	if err := ctx.Err(); err != nil {
		return nil, nil, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cats := make([]domain.MenuCategory, 0, len(m.categories))
	for _, c := range m.categories {
		if c.Active {
			cats = append(cats, c)
		}
	}
	menus := make([]domain.MenuItem, 0, len(m.menus))
	for _, mi := range m.menus {
		if mi.Active {
			if mi.OptionGroupIDs == nil {
				mi.OptionGroupIDs = []string{}
			}
			menus = append(menus, mi)
		}
	}
	groups := make([]domain.OptionGroup, 0, len(m.optionGroups))
	for _, g := range m.optionGroups {
		groups = append(groups, g)
	}
	return cats, menus, groups
}
