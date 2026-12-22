package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"carbooking/internal/auth"
	"carbooking/internal/booking"
)

// txn implements booking.Tx on top of a pgx transaction.
type txn struct{ tx pgx.Tx }

// bookingCols must match the scan order in scanBooking.
const bookingCols = `
  b.id::text, b.booking_no, b.status::text, b.version,
  b.requester_id::text, b.requester_name, b.requester_org_id::text, b.requester_org_name, b.requester_mobile,
  b.purpose, b.origin, b.destination, b.start_at, b.end_at, b.passengers,
  b.overtime_requested, b.overtime_detail,
  b.approver_id::text, b.approver_name, b.approved_at,
  b.vehicle_id::text, b.vehicle_plate, b.driver_id::text, b.driver_name,
  (SELECT d.mobile_number FROM users d WHERE d.id = b.driver_id),
  b.fleet_admin_id::text, b.fleet_admin_name, b.assigned_at,
  (b.km_start_expected * 100)::bigint, (b.km_start * 100)::bigint, b.km_start_override_reason,
  (b.km_end * 100)::bigint, b.completed_at,
  b.created_at, b.updated_at`

func scanBooking(row pgx.Row, requesterRole *string) (booking.Booking, error) {
	var (
		b                                        booking.Booking
		status                                   string
		overtimeDetail, approverID, approverName *string
		approvedAt, assignedAt, completedAt      *time.Time
		vehicleID, vehiclePlate, driverID        *string
		driverName, driverMobile                 *string
		fleetID, fleetName                       *string
		kmExpected, kmStart, kmEnd               *int64
		kmReason                                 *string
	)
	dest := []any{
		&b.ID, &b.No, &status, &b.Version,
		&b.Requester.ID, &b.Requester.Name, &b.Requester.OrgID, &b.Requester.OrgName, &b.Requester.Mobile,
		&b.Purpose, &b.Origin, &b.Destination, &b.StartAt, &b.EndAt, &b.Passengers,
		&b.Overtime.Requested, &overtimeDetail,
		&approverID, &approverName, &approvedAt,
		&vehicleID, &vehiclePlate, &driverID, &driverName, &driverMobile,
		&fleetID, &fleetName, &assignedAt,
		&kmExpected, &kmStart, &kmReason,
		&kmEnd, &completedAt,
		&b.CreatedAt, &b.UpdatedAt,
	}
	if requesterRole != nil {
		dest = append(dest, requesterRole)
	}
	if err := row.Scan(dest...); err != nil {
		return booking.Booking{}, err
	}

	b.Status = booking.Status(status)
	b.Overtime.Detail = strOrEmpty(overtimeDetail)
	b.ApproverID, b.ApproverName = strOrEmpty(approverID), strOrEmpty(approverName)
	if approvedAt != nil {
		b.ApprovedAt = *approvedAt
	}
	if vehicleID != nil { // the ck_resources_* constraints guarantee the rest is set too
		b.Assignment = &booking.Assignment{
			VehicleID: *vehicleID, VehiclePlate: strOrEmpty(vehiclePlate),
			DriverID: strOrEmpty(driverID), DriverName: strOrEmpty(driverName), DriverMobile: strOrEmpty(driverMobile),
			FleetAdminID: strOrEmpty(fleetID), FleetAdminName: strOrEmpty(fleetName),
		}
		if assignedAt != nil {
			b.Assignment.AssignedAt = *assignedAt
		}
	}
	if completedAt != nil && kmStart != nil && kmEnd != nil && kmExpected != nil { // ck_completed
		b.Completion = &booking.Completion{
			KMStart: booking.Odometer(*kmStart), KMEnd: booking.Odometer(*kmEnd),
			KMStartExpected: booking.Odometer(*kmExpected),
			KMStartReason:   strOrEmpty(kmReason), CompletedAt: *completedAt,
		}
	}
	return b, nil
}

// querier is the part of pgxpool.Pool and pgx.Tx that single-row reads need.
type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// selectBooking loads one booking plus the requester's current role. With lock
// it takes a row lock (FOR UPDATE) for use inside a command's transaction.
func selectBooking(ctx context.Context, q querier, id string, lock bool) (booking.Booking, error) {
	sql := `SELECT ` + bookingCols + `, u.role::text
		FROM bookings b JOIN users u ON u.id = b.requester_id
		WHERE b.id = $1::uuid`
	if lock {
		sql += ` FOR UPDATE OF b`
	}
	var role string
	b, err := scanBooking(q.QueryRow(ctx, sql, id), &role)
	if err != nil {
		return booking.Booking{}, mapErr("get booking", err)
	}
	b.Requester.Role = auth.Role(role)
	return b, nil
}

// Get (inside a command) row-locks the booking, so two commands on the same
// booking run one after the other and the second sees the new version. The
// UPDATE is also version-guarded, so correctness does not depend on the lock.
func (t *txn) Get(ctx context.Context, id string) (booking.Booking, error) {
	return selectBooking(ctx, t.tx, id, true)
}

// Insert creates the booking. id, booking_no, status (pending_approval),
// version and timestamps come from the DB defaults and triggers.
func (t *txn) Insert(ctx context.Context, b booking.Booking) (booking.Booking, error) {
	saved, err := scanBooking(t.tx.QueryRow(ctx, `
		INSERT INTO bookings AS b (
		  requester_id, requester_name, requester_org_id, requester_org_name, requester_mobile,
		  purpose, origin, destination, start_at, end_at, passengers,
		  overtime_requested, overtime_detail)
		VALUES ($1::uuid, $2, $3::uuid, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		RETURNING `+bookingCols,
		b.Requester.ID, b.Requester.Name, b.Requester.OrgID, b.Requester.OrgName, b.Requester.Mobile,
		b.Purpose, b.Origin, b.Destination, b.StartAt, b.EndAt, b.Passengers,
		b.Overtime.Requested, nullStr(b.Overtime.Detail)), nil)
	if err != nil {
		return booking.Booking{}, mapErr("insert booking", err)
	}
	saved.Requester.Role = b.Requester.Role
	return saved, nil
}

func nullTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func nullInt(p *booking.Odometer) *int64 {
	if p == nil {
		return nil
	}
	v := int64(*p)
	return &v
}

// Update writes every mutable column, guarded by the expected version. The
// booking row is already locked by Get, so zero rows means the booking vanished
// or the caller passed a stale version.
func (t *txn) Update(ctx context.Context, b booking.Booking, expected int) (booking.Booking, error) {
	var (
		vehicleID, vehiclePlate, driverID, driverName, fleetID, fleetName string
		assignedAt                                                        time.Time
		kmExpected, kmStart, kmEnd                                        *booking.Odometer
		kmReason                                                          string
		completedAt                                                       time.Time
	)
	if a := b.Assignment; a != nil {
		vehicleID, vehiclePlate, driverID, driverName = a.VehicleID, a.VehiclePlate, a.DriverID, a.DriverName
		fleetID, fleetName, assignedAt = a.FleetAdminID, a.FleetAdminName, a.AssignedAt
	}
	if c := b.Completion; c != nil {
		kmExpected, kmStart, kmEnd = &c.KMStartExpected, &c.KMStart, &c.KMEnd
		kmReason, completedAt = c.KMStartReason, c.CompletedAt
	}

	saved, err := scanBooking(t.tx.QueryRow(ctx, `
		UPDATE bookings AS b SET
		  status = $3::booking_status,
		  purpose = $4, origin = $5, destination = $6, start_at = $7, end_at = $8, passengers = $9,
		  overtime_requested = $10, overtime_detail = $11, requester_mobile = $12,
		  approver_id = $13::uuid, approver_name = $14, approved_at = $15,
		  vehicle_id = $16::uuid, vehicle_plate = $17, driver_id = $18::uuid, driver_name = $19,
		  fleet_admin_id = $20::uuid, fleet_admin_name = $21, assigned_at = $22,
		  km_start_expected = $23::bigint / 100.0, km_start = $24::bigint / 100.0,
		  km_start_override_reason = $25, km_end = $26::bigint / 100.0, completed_at = $27
		WHERE b.id = $1::uuid AND b.version = $2
		RETURNING `+bookingCols,
		b.ID, expected, string(b.Status),
		b.Purpose, b.Origin, b.Destination, b.StartAt, b.EndAt, b.Passengers,
		b.Overtime.Requested, nullStr(b.Overtime.Detail), b.Requester.Mobile,
		nullStr(b.ApproverID), nullStr(b.ApproverName), nullTime(b.ApprovedAt),
		nullStr(vehicleID), nullStr(vehiclePlate), nullStr(driverID), nullStr(driverName),
		nullStr(fleetID), nullStr(fleetName), nullTime(assignedAt),
		nullInt(kmExpected), nullInt(kmStart), nullStr(kmReason), nullInt(kmEnd), nullTime(completedAt)), nil)
	if err != nil {
		// "no rows" here means the version guard matched nothing
		if errors.Is(err, pgx.ErrNoRows) {
			return booking.Booking{}, booking.ErrVersionConflict
		}
		return booking.Booking{}, mapErr("update booking", err)
	}
	saved.Requester.Role = b.Requester.Role
	return saved, nil
}

func (t *txn) AddEvent(ctx context.Context, e booking.Event) error {
	_, err := t.tx.Exec(ctx, `
		INSERT INTO booking_events (booking_id, at, event_type, from_status, to_status, actor_id, actor_name, note)
		VALUES ($1::uuid, $2, $3::booking_event_type, NULLIF($4, '')::booking_status,
		        $5::booking_status, $6::uuid, $7, NULLIF($8, ''))`,
		e.BookingID, e.At, string(e.Type), string(e.From), string(e.To), e.ActorID, e.ActorName, e.Note)
	return mapErr("add event", err)
}
