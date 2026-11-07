package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

type UserAdminRepository struct {
	transactions *TransactionRunner
}

func NewUserAdminRepository(transactions *TransactionRunner) *UserAdminRepository {
	return &UserAdminRepository{transactions: transactions}
}

func (r *UserAdminRepository) LockUsers(ctx context.Context) error {
	_, err := r.transactions.Exec(ctx, `select pg_advisory_xact_lock(hashtext('staff_users'))`)
	return err
}

func (r *UserAdminRepository) UserByID(ctx context.Context, id string) (*domain.StaffUser, error) {
	var u domain.StaffUser
	err := r.transactions.QueryRow(ctx, `select id,username,name,role,password_hash,active from staff_users where id=$1 for update`, id).
		Scan(&u.ID, &u.Username, &u.Name, &u.Role, &u.PasswordHash, &u.Active)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &u, err
}

func (r *UserAdminRepository) InsertUser(ctx context.Context, u domain.StaffUser) error {
	_, err := r.transactions.Exec(ctx, `insert into staff_users(id,username,name,role,password_hash,active) values($1,$2,$3,$4,$5,$6)`,
		u.ID, u.Username, u.Name, u.Role, u.PasswordHash, u.Active)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return application.ErrUsernameTaken
	}
	return err
}

func (r *UserAdminRepository) UpdateUser(ctx context.Context, u domain.StaffUser) error {
	_, err := r.transactions.Exec(ctx, `update staff_users set name=$2,role=$3,active=$4,updated_at=now() where id=$1`, u.ID, u.Name, u.Role, u.Active)
	return err
}

func (r *UserAdminRepository) SetPasswordHash(ctx context.Context, id, hash string) error {
	_, err := r.transactions.Exec(ctx, `update staff_users set password_hash=$2,updated_at=now() where id=$1`, id, hash)
	return err
}

func (r *UserAdminRepository) ActiveAdmins(ctx context.Context) (n int, err error) {
	err = r.transactions.QueryRow(ctx, `select count(*) from staff_users where role='admin' and active`).Scan(&n)
	return
}

func (r *UserAdminRepository) RevokeUserSessions(ctx context.Context, id string, at time.Time) error {
	_, err := r.transactions.Exec(ctx, `update staff_sessions set revoked_at=$1 where user_id=$2 and revoked_at is null`, at, id)
	return err
}

func (r *UserAdminRepository) ClearLoginLock(ctx context.Context, username string) error {
	_, err := r.transactions.Exec(ctx, `delete from login_attempts where username=$1`, username)
	return err
}

func (r *UserAdminRepository) ListUsers(ctx context.Context) ([]domain.StaffUser, error) {
	rows, err := r.transactions.Query(ctx, `select id,username,name,role,active from staff_users order by username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := make([]domain.StaffUser, 0, 8)
	for rows.Next() {
		var u domain.StaffUser
		if err := rows.Scan(&u.ID, &u.Username, &u.Name, &u.Role, &u.Active); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

// Audit records who did what to whom. It never carries a password or hash.
func (r *UserAdminRepository) Audit(ctx context.Context, actorID, actorRole, action, userID string) error {
	_, err := r.transactions.Exec(ctx, `insert into audit_log(actor_id,actor_role,action,entity_type,entity_id) values($1,$2,$3,'user',$4)`,
		actorID, actorRole, action, userID)
	return err
}

var _ application.UserAdminRepository = (*UserAdminRepository)(nil)
