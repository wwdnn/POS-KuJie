package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

type AuthRepository struct {
	transactions *TransactionRunner
}

func NewAuthRepository(transactions *TransactionRunner) *AuthRepository {
	return &AuthRepository{transactions: transactions}
}

// LockAttempt creates the counter row up front and holds it, so two parallel
// guesses against one username cannot each read zero failures and both escape
// the lockout.
func (r *AuthRepository) LockAttempt(ctx context.Context, username string) (int, time.Time, error) {
	var failures int
	var lockedUntil *time.Time
	err := r.transactions.QueryRow(ctx, `insert into login_attempts(username) values($1)
		on conflict(username) do update set username=excluded.username
		returning failures, locked_until`, username).Scan(&failures, &lockedUntil)
	if err != nil {
		return 0, time.Time{}, err
	}
	if lockedUntil == nil {
		return failures, time.Time{}, nil
	}
	return failures, *lockedUntil, nil
}

func (r *AuthRepository) SaveAttempt(ctx context.Context, username string, failures int, lockedUntil time.Time) error {
	var locked *time.Time
	if !lockedUntil.IsZero() {
		locked = &lockedUntil
	}
	_, err := r.transactions.Exec(ctx, `update login_attempts set failures=$1, locked_until=$2, updated_at=now() where username=$3`,
		failures, locked, username)
	return err
}

func (r *AuthRepository) ClearAttempt(ctx context.Context, username string) error {
	_, err := r.transactions.Exec(ctx, `delete from login_attempts where username=$1`, username)
	return err
}

func (r *AuthRepository) UserByUsername(ctx context.Context, username string) (*domain.StaffUser, error) {
	var user domain.StaffUser
	err := r.transactions.QueryRow(ctx, `select id,username,name,role,password_hash,active from staff_users where username=$1`, username).
		Scan(&user.ID, &user.Username, &user.Name, &user.Role, &user.PasswordHash, &user.Active)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *AuthRepository) SaveStaffSession(ctx context.Context, session application.StaffSession, tokenHash []byte, deviceID string) error {
	_, err := r.transactions.Exec(ctx, `insert into staff_sessions(id,user_id,token_hash,device_id,created_at,last_seen_at,expires_at)
		values($1,$2,$3,nullif($4,''),$5,$5,$6)`,
		session.ID, session.UserID, tokenHash, deviceID, session.LastSeenAt, session.ExpiresAt)
	return err
}

func (r *AuthRepository) SessionByTokenHash(ctx context.Context, tokenHash []byte) (*application.StaffSession, *domain.StaffUser, error) {
	var session application.StaffSession
	var user domain.StaffUser
	err := r.transactions.QueryRow(ctx, `select s.id,s.user_id,s.last_seen_at,s.expires_at,
		u.id,u.username,u.name,u.role,u.password_hash,u.active
		from staff_sessions s join staff_users u on u.id=s.user_id
		where s.token_hash=$1 and s.revoked_at is null`, tokenHash).Scan(
		&session.ID, &session.UserID, &session.LastSeenAt, &session.ExpiresAt,
		&user.ID, &user.Username, &user.Name, &user.Role, &user.PasswordHash, &user.Active)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return &session, &user, nil
}

func (r *AuthRepository) TouchSession(ctx context.Context, sessionID string, at time.Time) error {
	_, err := r.transactions.Exec(ctx, `update staff_sessions set last_seen_at=$1 where id=$2`, at, sessionID)
	return err
}

func (r *AuthRepository) RevokeSessionByTokenHash(ctx context.Context, tokenHash []byte, at time.Time) error {
	_, err := r.transactions.Exec(ctx, `update staff_sessions set revoked_at=$1 where token_hash=$2 and revoked_at is null`, at, tokenHash)
	return err
}

func (r *AuthRepository) RevokeSessionsForUser(ctx context.Context, userID string, at time.Time) error {
	_, err := r.transactions.Exec(ctx, `update staff_sessions set revoked_at=$1 where user_id=$2 and revoked_at is null`, at, userID)
	return err
}

var _ application.AuthRepository = (*AuthRepository)(nil)
