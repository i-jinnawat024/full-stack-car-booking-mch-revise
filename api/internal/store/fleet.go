package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"carbooking/internal/booking"
	"carbooking/internal/fleet"
)

// FleetStore implements fleet.Store. It is a separate type from Store because
// the method names (List, Get, ...) already mean something else there.
type FleetStore struct{ pool *pgxpool.Pool }

var _ fleet.Store = (*FleetStore)(nil)

func (s *Store) Fleet() *FleetStore { return &FleetStore{pool: s.pool} }

const vehicleCols = `id::text, plate, vehicle_type, seats, status::text, (last_odometer * 100)::bigint`

type rowScanner interface{ Scan(dest ...any) error }

func scanVehicle(row rowScanner) (fleet.Vehicle, error) {
	var v fleet.Vehicle
	var status string
	var odo int64
	if err := row.Scan(&v.ID, &v.Plate, &v.Type, &v.Seats, &status, &odo); err != nil {
		return fleet.Vehicle{}, err
	}
	v.Status, v.LastOdometer = fleet.Status(status), booking.Odometer(odo)
	return v, nil
}

func fleetErr(op string, err error) error { return mapAdminErr(op, err, fleet.ErrNotFound, nil) }

func (s *FleetStore) List(ctx context.Context, f fleet.Filter) ([]fleet.Vehicle, error) {
	var q queryBuilder
	var where []string
	if f.Search != "" {
		like := q.arg("%" + likeEscaper.Replace(f.Search) + "%")
		where = append(where, fmt.Sprintf("(plate ILIKE %[1]s OR vehicle_type ILIKE %[1]s)", like))
	}
	if f.Status != "" {
		where = append(where, "status = "+q.arg(string(f.Status))+"::vehicle_status")
	}
	sql := `SELECT ` + vehicleCols + ` FROM vehicles`
	if len(where) > 0 {
		sql += ` WHERE ` + strings.Join(where, " AND ")
	}
	rows, err := s.pool.Query(ctx, sql+` ORDER BY plate`, q.args...)
	if err != nil {
		return nil, fleetErr("list vehicles", err)
	}
	defer rows.Close()
	out := []fleet.Vehicle{}
	for rows.Next() {
		v, err := scanVehicle(rows)
		if err != nil {
			return nil, fleetErr("list vehicles", err)
		}
		out = append(out, v)
	}
	return out, fleetErr("list vehicles", rows.Err())
}

func (s *FleetStore) Get(ctx context.Context, id string) (fleet.Vehicle, error) {
	v, err := scanVehicle(s.pool.QueryRow(ctx, `SELECT `+vehicleCols+` FROM vehicles WHERE id = $1::uuid`, id))
	return v, fleetErr("get vehicle", err)
}

func (s *FleetStore) Create(ctx context.Context, in fleet.NewVehicle) (fleet.Vehicle, error) {
	v, err := scanVehicle(s.pool.QueryRow(ctx, `
		INSERT INTO vehicles (plate, vehicle_type, seats, status, last_odometer)
		VALUES ($1, $2, $3, $4::vehicle_status, $5::bigint / 100.0)
		RETURNING `+vehicleCols, in.Plate, in.Type, in.Seats, string(in.Status), int64(in.LastOdometer)))
	return v, fleetErr("create vehicle", err)
}

func (s *FleetStore) Update(ctx context.Context, id string, c fleet.Changes) (fleet.Vehicle, error) {
	var status *string
	if c.Status != nil {
		st := string(*c.Status)
		status = &st
	}
	v, err := scanVehicle(s.pool.QueryRow(ctx, `
		UPDATE vehicles SET plate = COALESCE($2, plate), vehicle_type = COALESCE($3, vehicle_type),
		                    seats = COALESCE($4, seats), status = COALESCE($5::vehicle_status, status)
		WHERE id = $1::uuid
		RETURNING `+vehicleCols, id, c.Plate, c.Type, c.Seats, status))
	return v, fleetErr("update vehicle", err)
}

func (s *FleetStore) Delete(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM vehicles WHERE id = $1::uuid`, id)
	if err != nil {
		return fleetErr("delete vehicle", err)
	}
	if tag.RowsAffected() == 0 {
		return fleet.ErrNotFound
	}
	return nil
}
