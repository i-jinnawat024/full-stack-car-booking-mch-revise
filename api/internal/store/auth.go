package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"carbooking/internal/auth"
	"carbooking/internal/booking"
)

var _ auth.Store = (*Store)(nil)

const accountCols = `u.id::text, u.employee_id, u.first_name, u.last_name,
  o.id::text, o.name, o.short_name, u.role::text, u.mobile_number, u.email,
  u.is_active, u.must_change_password, u.created_at`

func scanAccount(row pgx.Row, withHash bool) (auth.Account, error) {
	var a auth.Account
	var role string
	var email *string
	dest := []any{&a.ID, &a.EmployeeID, &a.FirstName, &a.LastName,
		&a.Org.ID, &a.Org.Name, &a.Org.ShortName, &role, &a.Mobile, &email,
		&a.IsActive, &a.MustChangePassword, &a.CreatedAt}
	if withHash {
		dest = append(dest, &a.PasswordHash)
	}
	if err := row.Scan(dest...); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return auth.Account{}, auth.ErrNotFound
		}
		return auth.Account{}, mapAuthErr("account", err)
	}
	a.Role, a.Email = auth.Role(role), strOrEmpty(email)
	return a, nil
}

// mapAuthErr is mapErr for the auth package's sentinel errors (a malformed uuid
// is "not found" here too).
func mapAuthErr(op string, err error) error {
	mapped := mapErr(op, err)
	if errors.Is(mapped, booking.ErrNotFound) {
		return auth.ErrNotFound
	}
	return mapped
}

func (s *Store) AccountByEmployeeID(ctx context.Context, employeeID string) (auth.Account, error) {
	return scanAccount(s.pool.QueryRow(ctx, `SELECT `+accountCols+`, u.password_hash
		FROM users u JOIN organizations o ON o.id = u.organization_id
		WHERE u.employee_id = $1`, employeeID), true)
}

func (s *Store) AccountByID(ctx context.Context, id string) (auth.Account, error) {
	return scanAccount(s.pool.QueryRow(ctx, `SELECT `+accountCols+`, u.password_hash
		FROM users u JOIN organizations o ON o.id = u.organization_id
		WHERE u.id = $1::uuid`, id), true)
}

func (s *Store) CreateSession(ctx context.Context, n auth.NewSession) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO sessions (id_hash, user_id, created_at, expires_at) VALUES ($1, $2::uuid, $3, $4)`,
		n.IDHash, n.UserID, n.CreatedAt, n.ExpiresAt)
	return mapAuthErr("create session", err)
}

// SessionAccount finds a live session: unexpired, and the user is still active.
func (s *Store) SessionAccount(ctx context.Context, idHash []byte, now time.Time) (auth.Account, time.Time, error) {
	var expires time.Time
	var a auth.Account
	var role string
	var email *string
	err := s.pool.QueryRow(ctx, `SELECT `+accountCols+`, s.expires_at
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		JOIN organizations o ON o.id = u.organization_id
		WHERE s.id_hash = $1 AND s.expires_at > $2 AND u.is_active`, idHash, now).
		Scan(&a.ID, &a.EmployeeID, &a.FirstName, &a.LastName,
			&a.Org.ID, &a.Org.Name, &a.Org.ShortName, &role, &a.Mobile, &email,
			&a.IsActive, &a.MustChangePassword, &a.CreatedAt, &expires)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return auth.Account{}, time.Time{}, auth.ErrNotFound
		}
		return auth.Account{}, time.Time{}, mapErr("session account", err)
	}
	a.Role, a.Email = auth.Role(role), strOrEmpty(email)
	return a, expires, nil
}

func (s *Store) DeleteSession(ctx context.Context, idHash []byte) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE id_hash = $1`, idHash)
	return mapErr("delete session", err)
}

// SetPassword changes the hash and, atomically, ends the user's other sessions.
func (s *Store) SetPassword(ctx context.Context, u auth.PasswordUpdate) error {
	return pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE users SET password_hash = $2, must_change_password = $3 WHERE id = $1::uuid`,
			u.UserID, u.Hash, u.MustChange)
		if err != nil {
			return mapAuthErr("set password", err)
		}
		if tag.RowsAffected() == 0 {
			return auth.ErrNotFound
		}
		if u.RevokeSessions {
			// keep = NULL deletes every session; otherwise all except the given one
			if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1::uuid AND ($2::bytea IS NULL OR id_hash <> $2::bytea)`,
				u.UserID, u.KeepSession); err != nil {
				return mapErr("revoke sessions", err)
			}
		}
		return nil
	})
}

func (s *Store) DeleteExpiredSessions(ctx context.Context, now time.Time) (int, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at <= $1`, now)
	return int(tag.RowsAffected()), mapErr("purge sessions", err)
}
