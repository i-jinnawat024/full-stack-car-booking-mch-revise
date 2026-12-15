package store

import (
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"carbooking/internal/platform/apperr"
)

// Postgres SQLSTATE codes the admin CRUD stores translate.
const (
	codeUniqueViolation     = "23505"
	codeForeignKeyViolation = "23503"
)

// uniqueFields names the field behind each unique constraint, for the DUPLICATE response.
var uniqueFields = map[string]string{
	"vehicles_plate_key":     "plate",
	"users_employee_id_key":  "employee_id",
	"organizations_name_key": "name",
}

// mapAdminErr translates driver errors for the vehicle / user / organisation
// stores: a missing row or malformed uuid -> notFound, a taken unique value ->
// *apperr.DuplicateError, a foreign key that still points at the row -> apperr.ErrInUse.
// fkInvalid, when set, maps a violated FK (by constraint name) on an insert or
// update into a validation error on that field instead (e.g. unknown organisation).
func mapAdminErr(op string, err, notFound error, fkInvalid map[string]string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case codeInvalidText:
			return notFound
		case codeUniqueViolation:
			if f, ok := uniqueFields[pg.ConstraintName]; ok {
				return &apperr.DuplicateError{Field: f}
			}
		case codeForeignKeyViolation:
			if f, ok := fkInvalid[pg.ConstraintName]; ok {
				return apperr.Invalid(f, "not found")
			}
			return apperr.ErrInUse
		}
	}
	return fmt.Errorf("store: %s: %w", op, err)
}
