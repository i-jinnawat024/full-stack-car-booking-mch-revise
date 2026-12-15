package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"carbooking/internal/auth"
)

// ErrEmployeeIDTaken is returned by CreateUser for a duplicate employee_id.
var ErrEmployeeIDTaken = errors.New("employee id already exists")

type NewUser struct {
	EmployeeID   string
	PasswordHash string
	FirstName    string
	LastName     string
	OrgName      string // created if it does not exist yet
	OrgShortName string // used only when the organisation is created
	Role         auth.Role
	Mobile       string
	Email        string
	MustChange   bool
}

// CreateUser inserts a user (and their organisation if new) and returns the id.
// It exists for the adminctl command that creates the first accounts; the
// users feature (openapi /users) will build on it.
func (s *Store) CreateUser(ctx context.Context, u NewUser) (string, error) {
	var id string
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		var org string
		if err := tx.QueryRow(ctx, `
			INSERT INTO organizations (name, short_name) VALUES ($1, $2)
			ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name
			RETURNING id::text`, u.OrgName, u.OrgShortName).Scan(&org); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `
			INSERT INTO users (employee_id, password_hash, first_name, last_name, organization_id,
			                   role, mobile_number, email, must_change_password)
			VALUES ($1, $2, $3, $4, $5::uuid, $6::user_role, $7, NULLIF($8, ''), $9)
			RETURNING id::text`,
			u.EmployeeID, u.PasswordHash, u.FirstName, u.LastName, org, string(u.Role), u.Mobile, u.Email, u.MustChange).Scan(&id)
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == "users_employee_id_key" {
		return "", ErrEmployeeIDTaken
	}
	return id, mapErr("create user", err)
}
