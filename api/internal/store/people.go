package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"carbooking/internal/auth"
	"carbooking/internal/people"
)

// PeopleStore implements people.Store (users and organisations).
type PeopleStore struct{ pool *pgxpool.Pool }

var _ people.Store = (*PeopleStore)(nil)

func (s *Store) People() *PeopleStore { return &PeopleStore{pool: s.pool} }

var peopleFKs = map[string]string{"users_organization_id_fkey": "organization_id"}

func peopleErr(op string, err error) error {
	return mapAdminErr(op, err, people.ErrNotFound, peopleFKs)
}

func scanUser(row rowScanner) (people.User, error) {
	var u people.User
	var role string
	var email *string
	if err := row.Scan(&u.ID, &u.EmployeeID, &u.FirstName, &u.LastName,
		&u.Org.ID, &u.Org.Name, &u.Org.ShortName, &role, &u.Mobile, &email,
		&u.IsActive, &u.MustChangePassword, &u.CreatedAt); err != nil {
		return people.User{}, err
	}
	u.Role, u.Email = auth.Role(role), strOrEmpty(email)
	return u, nil
}

// roleOrder is the display order of the old screen: approvers first.
const roleOrder = `CASE u.role WHEN 'approver' THEN 1 WHEN 'admin' THEN 2 WHEN 'user' THEN 3 ELSE 4 END`

func (s *PeopleStore) ListUsers(ctx context.Context, f people.UserFilter) ([]people.User, int, error) {
	var q queryBuilder
	var where []string
	if f.Search != "" {
		like := q.arg("%" + likeEscaper.Replace(f.Search) + "%")
		where = append(where, fmt.Sprintf(`(u.first_name || ' ' || u.last_name ILIKE %[1]s OR u.employee_id ILIKE %[1]s OR o.name ILIKE %[1]s)`, like))
	}
	if f.Role != "" {
		where = append(where, "u.role = "+q.arg(string(f.Role))+"::user_role")
	}
	if f.OrgID != "" {
		where = append(where, "u.organization_id = "+q.arg(f.OrgID)+"::uuid")
	}
	if f.Active != nil {
		where = append(where, "u.is_active = "+q.arg(*f.Active))
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}
	const from = ` FROM users u JOIN organizations o ON o.id = u.organization_id`

	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*)`+from+cond, q.args...).Scan(&total); err != nil {
		return nil, 0, peopleErr("count users", err)
	}
	limit, offset := q.arg(f.PageSize), q.arg((f.Page-1)*f.PageSize)
	rows, err := s.pool.Query(ctx, `SELECT `+accountCols+from+cond+
		` ORDER BY `+roleOrder+`, u.first_name, u.last_name, u.employee_id LIMIT `+limit+` OFFSET `+offset, q.args...)
	if err != nil {
		return nil, 0, peopleErr("list users", err)
	}
	defer rows.Close()
	out := []people.User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, 0, peopleErr("list users", err)
		}
		out = append(out, u)
	}
	return out, total, peopleErr("list users", rows.Err())
}

func (s *PeopleStore) User(ctx context.Context, id string) (people.User, error) {
	u, err := scanUser(s.pool.QueryRow(ctx, `SELECT `+accountCols+`
		FROM users u JOIN organizations o ON o.id = u.organization_id WHERE u.id = $1::uuid`, id))
	return u, peopleErr("get user", err)
}

func (s *PeopleStore) CreateUser(ctx context.Context, r people.UserRecord) (people.User, error) {
	u, err := scanUser(s.pool.QueryRow(ctx, `
		WITH u AS (
		  INSERT INTO users (employee_id, password_hash, first_name, last_name, organization_id, role,
		                     mobile_number, email, must_change_password)
		  VALUES ($1, $2, $3, $4, $5::uuid, $6::user_role, $7, NULLIF($8, ''), true)
		  RETURNING *)
		SELECT `+accountCols+` FROM u JOIN organizations o ON o.id = u.organization_id`,
		r.EmployeeID, r.PasswordHash, r.FirstName, r.LastName, r.OrgID, string(r.Role), r.Mobile, r.Email))
	return u, peopleErr("create user", err)
}

func (s *PeopleStore) UpdateUser(ctx context.Context, id string, c people.UserChanges) (people.User, error) {
	var role *string
	if c.Role != nil {
		r := string(*c.Role)
		role = &r
	}
	emailSet, email := c.Email != nil, ""
	if emailSet {
		email = *c.Email
	}
	var out people.User
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		u, err := scanUser(tx.QueryRow(ctx, `
			WITH u AS (
			  UPDATE users SET
			    first_name = COALESCE($2, first_name), last_name = COALESCE($3, last_name),
			    organization_id = COALESCE($4::uuid, organization_id), role = COALESCE($5::user_role, role),
			    mobile_number = COALESCE($6, mobile_number),
			    email = CASE WHEN $7::boolean THEN NULLIF($8::text, '') ELSE email END,
			    is_active = COALESCE($9::boolean, is_active)
			  WHERE id = $1::uuid
			  RETURNING *)
			SELECT `+accountCols+` FROM u JOIN organizations o ON o.id = u.organization_id`,
			id, c.FirstName, c.LastName, c.OrgID, role, c.Mobile, emailSet, email, c.IsActive))
		if err != nil {
			return err
		}
		if !u.IsActive {
			// A deactivated user's sessions are already refused (SessionAccount checks is_active);
			// delete them too so that reactivating the account does not bring them back.
			if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1::uuid`, id); err != nil {
				return err
			}
		}
		out = u
		return nil
	})
	return out, peopleErr("update user", err)
}

func (s *PeopleStore) Organizations(ctx context.Context) ([]people.Organization, error) {
	rows, err := s.pool.Query(ctx, `SELECT id::text, name, short_name FROM organizations ORDER BY name`)
	if err != nil {
		return nil, peopleErr("list organizations", err)
	}
	defer rows.Close()
	out := []people.Organization{}
	for rows.Next() {
		var o people.Organization
		if err := rows.Scan(&o.ID, &o.Name, &o.ShortName); err != nil {
			return nil, peopleErr("list organizations", err)
		}
		out = append(out, o)
	}
	return out, peopleErr("list organizations", rows.Err())
}

func (s *PeopleStore) CreateOrganization(ctx context.Context, in people.OrganizationInput) (people.Organization, error) {
	var o people.Organization
	err := s.pool.QueryRow(ctx, `INSERT INTO organizations (name, short_name) VALUES ($1, $2) RETURNING id::text, name, short_name`,
		in.Name, in.ShortName).Scan(&o.ID, &o.Name, &o.ShortName)
	return o, peopleErr("create organization", err)
}

func (s *PeopleStore) UpdateOrganization(ctx context.Context, id string, in people.OrganizationInput) (people.Organization, error) {
	var o people.Organization
	err := s.pool.QueryRow(ctx, `UPDATE organizations SET name = $2, short_name = $3 WHERE id = $1::uuid RETURNING id::text, name, short_name`,
		id, in.Name, in.ShortName).Scan(&o.ID, &o.Name, &o.ShortName)
	return o, peopleErr("update organization", err)
}
