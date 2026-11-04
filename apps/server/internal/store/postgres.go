//go:build postgres

package store

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/thekujie/server/internal/domain"
	"golang.org/x/crypto/bcrypt"
	"time"
)

//go:embed postgres/schema.sql
var postgresSchema string
var _ embed.FS

// PostgresStore is an opt-in persistence implementation.
type PostgresStore struct{ pool *pgxpool.Pool }

func NewPostgres(ctx context.Context, url string) (*PostgresStore, error) {
	p, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	if _, err = p.Exec(ctx, postgresSchema); err != nil {
		p.Close()
		return nil, err
	}
	return &PostgresStore{p}, nil
}
func (p *PostgresStore) Ping(ctx context.Context) error { return p.pool.Ping(ctx) }
func (p *PostgresStore) Close() error                   { p.pool.Close(); return nil }
func (p *PostgresStore) AddUser(ctx context.Context, u domain.StaffUser) error {
	_, err := p.pool.Exec(ctx, `INSERT INTO staff_users(id,username,name,role,password_hash,active) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(username) DO UPDATE SET name=$3,role=$4,password_hash=$5,active=$6`, u.ID, u.Username, u.Name, u.Role, u.PasswordHash, u.Active)
	return err
}
func (p *PostgresStore) Login(ctx context.Context, name, password string, now time.Time) (domain.StaffUser, string, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return domain.StaffUser{}, "", err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `INSERT INTO login_attempts(username) VALUES($1) ON CONFLICT DO NOTHING`, name)
	if err != nil {
		return domain.StaffUser{}, "", err
	}
	var failures int
	var locked *time.Time
	err = tx.QueryRow(ctx, `SELECT failures,locked_until FROM login_attempts WHERE username=$1 FOR UPDATE`, name).Scan(&failures, &locked)
	if err != nil {
		return domain.StaffUser{}, "", err
	}
	if locked != nil && now.Before(*locked) {
		return domain.StaffUser{}, "", ErrLocked
	}
	var u domain.StaffUser
	err = tx.QueryRow(ctx, `SELECT id,username,name,role,password_hash,active FROM staff_users WHERE username=$1`, name).Scan(&u.ID, &u.Username, &u.Name, &u.Role, &u.PasswordHash, &u.Active)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return domain.StaffUser{}, "", err
	}
	if err != nil || !u.Active || bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
		failures++
		var until *time.Time
		if failures >= 5 {
			t := now.Add(5 * time.Minute)
			until = &t
			failures = 0
		}
		_, err = tx.Exec(ctx, `UPDATE login_attempts SET failures=$2,locked_until=$3 WHERE username=$1`, name, failures, until)
		if err != nil {
			return domain.StaffUser{}, "", err
		}
		if err = tx.Commit(ctx); err != nil {
			return domain.StaffUser{}, "", err
		}
		return domain.StaffUser{}, "", ErrInvalid
	}
	raw := make([]byte, 32)
	if _, err = rand.Read(raw); err != nil {
		return domain.StaffUser{}, "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	_, err = tx.Exec(ctx, `INSERT INTO auth_tokens(token,username) VALUES($1,$2)`, token, name)
	if err != nil {
		return domain.StaffUser{}, "", err
	}
	_, err = tx.Exec(ctx, `UPDATE login_attempts SET failures=0,locked_until=NULL WHERE username=$1`, name)
	if err != nil {
		return domain.StaffUser{}, "", err
	}
	err = tx.Commit(ctx)
	return u, token, err
}
func (p *PostgresStore) UserByToken(ctx context.Context, t string) (domain.StaffUser, error) {
	var u domain.StaffUser
	err := p.pool.QueryRow(ctx, `SELECT u.id,u.username,u.name,u.role,u.password_hash,u.active FROM staff_users u JOIN auth_tokens t ON t.username=u.username WHERE t.token=$1 AND u.active`, t).Scan(&u.ID, &u.Username, &u.Name, &u.Role, &u.PasswordHash, &u.Active)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return u, err
}
func (p *PostgresStore) Logout(ctx context.Context, t string) error {
	_, err := p.pool.Exec(ctx, `DELETE FROM auth_tokens WHERE token=$1`, t)
	return err
}
func (p *PostgresStore) CurrentSession(ctx context.Context) (domain.OperationalSession, error) {
	var s domain.OperationalSession
	err := p.pool.QueryRow(ctx, `SELECT id,status,cash_account_id,physical_amount_rp,difference_reason,opened_at,version FROM operational_sessions WHERE status IN ('active_accepting','stopped_accepting','pending_close') LIMIT 1`).Scan(&s.ID, &s.Status, &s.CashAccountID, &s.PhysicalAmountRp, &s.DifferenceReason, &s.OpenedAt, &s.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.OperationalSession{Status: domain.NotOpen}, nil
	}
	return s, err
}
func (p *PostgresStore) ApplyAction(ctx context.Context, u domain.StaffUser, a Action) (any, error) {
	// TODO: persist action_id dedup and expected_version checks in the same transaction for PostgreSQL.
	if a.ID == "" || a.Type == "" || a.OccurredAt.IsZero() {
		return nil, ErrInvalid
	}
	switch a.Type {
	case "session.open":
		var v struct {
			SessionID        string `json:"session_id"`
			CashAccountID    string `json:"cash_account_id"`
			PhysicalAmountRp int64  `json:"physical_amount_rp"`
			DifferenceReason string `json:"difference_reason"`
		}
		if json.Unmarshal(a.Payload, &v) != nil || v.SessionID == "" || v.PhysicalAmountRp < 0 {
			return nil, ErrInvalid
		}
		s := domain.OperationalSession{ID: v.SessionID, Status: domain.ActiveAccepting, CashAccountID: v.CashAccountID, PhysicalAmountRp: v.PhysicalAmountRp, DifferenceReason: v.DifferenceReason, OpenedAt: time.Now().UTC(), Version: 1}
		_, err := p.pool.Exec(ctx, `INSERT INTO operational_sessions(id,status,cash_account_id,physical_amount_rp,difference_reason,opened_at,version) VALUES($1,$2,$3,$4,$5,$6,$7)`, s.ID, s.Status, s.CashAccountID, s.PhysicalAmountRp, s.DifferenceReason, s.OpenedAt, s.Version)
		if err != nil {
			return nil, ErrConflict
		}
		return s, nil
	case "session.stop_orders":
		var v struct {
			SessionID       string `json:"session_id"`
			ExpectedVersion int64  `json:"expected_version"`
		}
		if json.Unmarshal(a.Payload, &v) != nil {
			return nil, ErrInvalid
		}
		var s domain.OperationalSession
		err := p.pool.QueryRow(ctx, `UPDATE operational_sessions SET status='stopped_accepting',version=version+1 WHERE id=$1 AND status='active_accepting' AND version=$2 RETURNING id,status,cash_account_id,physical_amount_rp,difference_reason,opened_at,version`, v.SessionID, v.ExpectedVersion).Scan(&s.ID, &s.Status, &s.CashAccountID, &s.PhysicalAmountRp, &s.DifferenceReason, &s.OpenedAt, &s.Version)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrConflict
		}
		return s, err
	case "menu.set_availability":
		var v struct {
			MenuID          string `json:"menu_id"`
			Available       *bool  `json:"available"`
			SoldOut         *bool  `json:"sold_out"`
			ExpectedVersion int64  `json:"expected_version"`
		}
		if json.Unmarshal(a.Payload, &v) != nil || v.MenuID == "" || (v.Available == nil && v.SoldOut == nil) {
			return nil, ErrInvalid
		}
		available := false
		if v.Available != nil {
			available = *v.Available
		} else {
			available = !*v.SoldOut
		}
		var body []byte
		err := p.pool.QueryRow(ctx, `UPDATE menu_items SET body=jsonb_set(body,'{available}',to_jsonb($1::boolean)),version=version+1 WHERE id=$2 AND version=$3 RETURNING body`, available, v.MenuID, v.ExpectedVersion).Scan(&body)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrConflict
		}
		if err != nil {
			return nil, err
		}
		var result map[string]any
		err = json.Unmarshal(body, &result)
		return result, err
	case "catalog.upsert_category", "catalog.upsert_work_group", "catalog.upsert_menu", "catalog.upsert_option_group", "table.upsert":
		table, idField := map[string][2]string{"catalog.upsert_category": {"menu_categories", "category_id"}, "catalog.upsert_work_group": {"work_groups", "group_id"}, "catalog.upsert_menu": {"menu_items", "menu_id"}, "catalog.upsert_option_group": {"option_groups", "group_id"}, "table.upsert": {"cafe_tables", "table_id"}, "menu.set_availability": {"menu_items", "menu_id"}}[a.Type][0], map[string][2]string{"catalog.upsert_category": {"menu_categories", "category_id"}, "catalog.upsert_work_group": {"work_groups", "group_id"}, "catalog.upsert_menu": {"menu_items", "menu_id"}, "catalog.upsert_option_group": {"option_groups", "group_id"}, "table.upsert": {"cafe_tables", "table_id"}, "menu.set_availability": {"menu_items", "menu_id"}}[a.Type][1]
		var v map[string]any
		if json.Unmarshal(a.Payload, &v) != nil {
			return nil, ErrInvalid
		}
		id, _ := v[idField].(string)
		if id == "" {
			return nil, ErrInvalid
		}
		expected, ok := v["expected_version"].(float64)
		if !ok {
			expected, ok = v["version"].(float64)
		}
		if !ok {
			return nil, ErrInvalid
		}
		if expected < 0 {
			return nil, ErrInvalid
		}
		delete(v, "expected_version")
		v["version"] = int64(expected) + 1
		body, _ := json.Marshal(v)
		if expected != 0 {
			var exists bool
			err := p.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM `+table+` WHERE id=$1)`, id).Scan(&exists)
			if err != nil {
				return nil, err
			}
			if !exists {
				return nil, ErrConflict
			}
		}
		query := `INSERT INTO ` + table + `(id,body,version) VALUES($1,$2,1) ON CONFLICT(id) DO UPDATE SET body=$2,version=` + table + `.version+1 WHERE ` + table + `.version=$3 RETURNING version`
		var version int64
		err := p.pool.QueryRow(ctx, query, id, body, int64(expected)).Scan(&version)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrConflict
		}
		if err != nil {
			return nil, err
		}
		v["version"] = version
		return v, nil
	default:
		return nil, ErrInvalid
	}
}

var _ Store = (*PostgresStore)(nil)
