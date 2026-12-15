// Package auth defines who is making a request. It holds no HTTP or DB code,
// so domain packages (booking, ...) can depend on it without pulling in
// infrastructure. Session handling, password hashing and CSRF live here later.
package auth

// Role mirrors the user_role enum in api/db/migrations.
type Role string

const (
	RoleUser     Role = "user"     // พนักงาน
	RoleApprover Role = "approver" // ผู้อนุมัติ (หัวหน้า)
	RoleAdmin    Role = "admin"    // ผู้จัดรถ
	RoleDriver   Role = "driver"   // พนักงานขับรถ
)

// Principal is the authenticated caller, resolved by middleware from the
// session and passed explicitly into every use case (never read from a
// global or from context deep inside domain code).
type Principal struct {
	UserID string
	Name   string // snapshotted into bookings/events, e.g. approver_name
	OrgID  string
	Role   Role
}
