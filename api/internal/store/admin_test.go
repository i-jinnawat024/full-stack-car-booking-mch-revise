package store

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"carbooking/internal/auth"
	"carbooking/internal/booking"
	"carbooking/internal/fleet"
	"carbooking/internal/people"
	"carbooking/internal/platform/apperr"
	"carbooking/internal/platform/clock"
)

const noSuchID = "00000000-0000-0000-0000-000000000000"

func dupField(t *testing.T, label string, err error) string {
	t.Helper()
	var d *apperr.DuplicateError
	if !errors.As(err, &d) || !errors.Is(err, apperr.ErrDuplicate) {
		t.Fatalf("%s: want a duplicate error, got %v", label, err)
	}
	return d.Field
}

func plates(vs []fleet.Vehicle) []string {
	out := []string{}
	for _, v := range vs {
		out = append(out, v.Plate)
	}
	return out
}

func TestFleetStore(t *testing.T) {
	f := setup(t) // already has 1กก 1111 (4 seats), 2ขข 2222 (9 seats), 3คค 3333 (unavailable)
	fs := f.store.Fleet()

	v, err := fs.Create(ctx, fleet.NewVehicle{Plate: "4งง 4444", Type: "รถกระบะ", Seats: 2, Status: fleet.StatusAvailable, LastOdometer: 1234_56})
	if err != nil {
		t.Fatal(err)
	}
	if v.ID == "" || v.Plate != "4งง 4444" || v.Type != "รถกระบะ" || v.Seats != 2 || v.Status != fleet.StatusAvailable || v.LastOdometer != 1234_56 {
		t.Errorf("created: %+v", v)
	}
	if got, err := fs.Get(ctx, v.ID); err != nil || got != v {
		t.Errorf("get: %+v %v", got, err)
	}
	if _, err := fs.Create(ctx, fleet.NewVehicle{Plate: "4งง 4444", Type: "x", Seats: 1, Status: fleet.StatusAvailable}); dupField(t, "duplicate plate", err) != "plate" {
		t.Error("wrong field")
	}

	// list: ordered by plate, filters, LIKE wildcards are literal
	all, err := fs.List(ctx, fleet.Filter{})
	if err != nil || !reflect.DeepEqual(plates(all), []string{"1กก 1111", "2ขข 2222", "3คค 3333", "4งง 4444"}) {
		t.Errorf("all: %v %v", plates(all), err)
	}
	if got, _ := fs.List(ctx, fleet.Filter{Status: fleet.StatusUnavailable}); !reflect.DeepEqual(plates(got), []string{"3คค 3333"}) {
		t.Errorf("unavailable: %v", plates(got))
	}
	if got, _ := fs.List(ctx, fleet.Filter{Search: "กระบะ"}); !reflect.DeepEqual(plates(got), []string{"4งง 4444"}) {
		t.Errorf("search by type: %v", plates(got))
	}
	if got, _ := fs.List(ctx, fleet.Filter{Search: "2ขข"}); !reflect.DeepEqual(plates(got), []string{"2ขข 2222"}) {
		t.Errorf("search by plate: %v", plates(got))
	}
	if got, _ := fs.List(ctx, fleet.Filter{Search: "รถ", Status: fleet.StatusAvailable}); len(got) != 4-1 {
		t.Errorf("search + status: %v", plates(got))
	}
	for _, wild := range []string{"%", "_", `\`} {
		if got, err := fs.List(ctx, fleet.Filter{Search: wild}); err != nil || len(got) != 0 {
			t.Errorf("search %q matched %v (%v): wildcards must be literal", wild, plates(got), err)
		}
	}
	if got, err := fs.List(ctx, fleet.Filter{Search: "no such vehicle"}); err != nil || got == nil || len(got) != 0 {
		t.Errorf("empty result must be an empty non-nil list: %#v %v", got, err)
	}

	// partial update: only what is given changes, the odometer never does
	seats := 7
	st := fleet.StatusUnavailable
	upd, err := fs.Update(ctx, v.ID, fleet.Changes{Seats: &seats, Status: &st})
	if err != nil || upd.Seats != 7 || upd.Status != fleet.StatusUnavailable || upd.Plate != "4งง 4444" || upd.Type != "รถกระบะ" || upd.LastOdometer != 1234_56 {
		t.Errorf("update: %+v %v", upd, err)
	}
	plate := "5จจ 5555"
	if upd, err := fs.Update(ctx, v.ID, fleet.Changes{Plate: &plate}); err != nil || upd.Plate != plate || upd.Seats != 7 {
		t.Errorf("rename plate: %+v %v", upd, err)
	}
	taken := "1กก 1111"
	if _, err := fs.Update(ctx, v.ID, fleet.Changes{Plate: &taken}); dupField(t, "rename onto a taken plate", err) != "plate" {
		t.Error("wrong field")
	}
	_, err = fs.Update(ctx, noSuchID, fleet.Changes{Seats: &seats})
	wantErr(t, "update missing", err, fleet.ErrNotFound)
	_, err = fs.Get(ctx, noSuchID)
	wantErr(t, "get missing", err, fleet.ErrNotFound)
	_, err = fs.Get(ctx, "not-a-uuid")
	wantErr(t, "get malformed", err, fleet.ErrNotFound)
	wantErr(t, "delete missing", fs.Delete(ctx, noSuchID), fleet.ErrNotFound)

	// a plate change does not rewrite old bookings (they hold a snapshot)
	b := f.approved(t, slot(48))
	b, err = f.assign(b, f.v4seat, f.driver)
	if err != nil {
		t.Fatal(err)
	}
	newPlate := "9ฮฮ 9999"
	if _, err := fs.Update(ctx, f.v4seat, fleet.Changes{Plate: &newPlate}); err != nil {
		t.Fatal(err)
	}
	if got := f.get(t, b.ID); got.Assignment == nil || got.Assignment.VehiclePlate != "1กก 1111" {
		t.Errorf("booking snapshot changed with the vehicle: %+v", got.Assignment)
	}
	// setting a vehicle unavailable does not disturb a booking already assigned to it
	un := fleet.StatusUnavailable
	if _, err := fs.Update(ctx, f.v4seat, fleet.Changes{Status: &un}); err != nil {
		t.Fatal(err)
	}
	if got := f.get(t, b.ID); got.Status != booking.StatusAssigned {
		t.Errorf("assigned booking disturbed: %s", got.Status)
	}

	// delete: a vehicle with history is kept, an unused one goes
	wantErr(t, "assigned vehicle", fs.Delete(ctx, f.v4seat), apperr.ErrInUse)
	if _, err := f.svc.Complete(ctx, f.admin, b.ID, booking.CompleteInput{Version: b.Version, KMStart: 1000_00, KMEnd: 1010_00}); err != nil {
		t.Fatal(err)
	}
	wantErr(t, "vehicle of a completed booking", fs.Delete(ctx, f.v4seat), apperr.ErrInUse)
	if _, err := fs.Get(ctx, f.v4seat); err != nil {
		t.Errorf("a refused delete removed the vehicle: %v", err)
	}
	if err := fs.Delete(ctx, v.ID); err != nil {
		t.Fatalf("unused vehicle: %v", err)
	}
	_, err = fs.Get(ctx, v.ID)
	wantErr(t, "after delete", err, fleet.ErrNotFound)

	// after the booking that used it is cancelled the vehicle is released and can go
	c := f.approved(t, slot(72))
	c, err = f.assign(c, f.v9seat, f.driver)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Cancel(ctx, f.user, c.ID, c.Version, ""); err != nil {
		t.Fatal(err)
	}
	if err := fs.Delete(ctx, f.v9seat); err != nil {
		t.Errorf("vehicle of a cancelled booking: %v", err)
	}
}

func userNames(us []people.User) []string {
	out := []string{}
	for _, u := range us {
		out = append(out, u.EmployeeID)
	}
	return out
}

func TestPeopleStoreUsers(t *testing.T) {
	f := setup(t)
	ps := f.store.People()
	// fixture: e1 user(org1) e2 approver(org1) e3 approver(org1) e4 admin(org2) e5 driver(org2) e6 driver(org2) e7 user(org2) e8 approver(org2)

	// order: approver, admin, user, driver; then first name
	all, total, err := ps.ListUsers(ctx, people.UserFilter{Page: 1, PageSize: 50})
	if err != nil || total != 8 {
		t.Fatalf("%d %v", total, err)
	}
	roles := []auth.Role{}
	for _, u := range all {
		roles = append(roles, u.Role)
	}
	wantRoles := []auth.Role{auth.RoleApprover, auth.RoleApprover, auth.RoleApprover, auth.RoleAdmin, auth.RoleUser, auth.RoleUser, auth.RoleDriver, auth.RoleDriver}
	if !reflect.DeepEqual(roles, wantRoles) {
		t.Errorf("order of roles: %v", roles)
	}
	if first := all[0]; first.Org.Name == "" || first.Org.ShortName == "" || first.Mobile != "0812345678" || first.CreatedAt.IsZero() {
		t.Errorf("row not fully populated: %+v", first)
	}

	ids := func(fl people.UserFilter) []string {
		fl.Page, fl.PageSize = 1, 50
		us, _, err := ps.ListUsers(ctx, fl)
		if err != nil {
			t.Fatal(err)
		}
		return userNames(us)
	}
	sortedIDs := func(in []string) []string { out := append([]string(nil), in...); sortStrings(out); return out }
	yes, no := true, false
	if got := sortedIDs(ids(people.UserFilter{Role: auth.RoleDriver})); !reflect.DeepEqual(got, []string{"e5", "e6"}) {
		t.Errorf("role filter: %v", got)
	}
	if got := sortedIDs(ids(people.UserFilter{OrgID: f.org1})); !reflect.DeepEqual(got, []string{"e1", "e2", "e3"}) {
		t.Errorf("org filter: %v", got)
	}
	if got := ids(people.UserFilter{Search: "e7"}); !reflect.DeepEqual(got, []string{"e7"}) {
		t.Errorf("search by employee id: %v", got)
	}
	if got := ids(people.UserFilter{Search: "ผู้จัดรถ"}); !reflect.DeepEqual(got, []string{"e4"}) {
		t.Errorf("search by first name: %v", got)
	}
	if got := ids(people.UserFilter{Search: "ผู้จัดรถ ทดสอบ"}); !reflect.DeepEqual(got, []string{"e4"}) {
		t.Errorf("search by full name: %v", got)
	}
	if got := ids(people.UserFilter{Search: "ฝ่ายหนึ่ง"}); len(got) != 3 {
		t.Errorf("search by organisation name: %v", got)
	}
	for _, wild := range []string{"%", "_"} {
		if got := ids(people.UserFilter{Search: wild}); len(got) != 0 {
			t.Errorf("search %q matched %v", wild, got)
		}
	}
	if _, err := f.pool.Exec(ctx, `UPDATE users SET is_active = false WHERE employee_id = 'e6'`); err != nil {
		t.Fatal(err)
	}
	if got := ids(people.UserFilter{Active: &no}); !reflect.DeepEqual(got, []string{"e6"}) {
		t.Errorf("inactive: %v", got)
	}
	if got := ids(people.UserFilter{Active: &yes}); len(got) != 7 {
		t.Errorf("active: %v", got)
	}
	// paging: total ignores the page, pages are disjoint and complete
	p1, total, _ := ps.ListUsers(ctx, people.UserFilter{Page: 1, PageSize: 3})
	p3, total3, _ := ps.ListUsers(ctx, people.UserFilter{Page: 3, PageSize: 3})
	p4, _, _ := ps.ListUsers(ctx, people.UserFilter{Page: 4, PageSize: 3})
	if total != 8 || total3 != 8 || len(p1) != 3 || len(p3) != 2 || len(p4) != 0 || p4 == nil {
		t.Errorf("paging: %d/%d, %d %d %d", total, total3, len(p1), len(p3), len(p4))
	}
	if p1[0].EmployeeID != all[0].EmployeeID || p3[0].EmployeeID != all[6].EmployeeID {
		t.Error("pages do not follow the overall order")
	}

	if u, err := ps.User(ctx, f.user.UserID); err != nil || u.EmployeeID != "e1" || u.Org.ID != f.org1 {
		t.Errorf("get: %+v %v", u, err)
	}
	_, err = ps.User(ctx, noSuchID)
	wantErr(t, "missing", err, people.ErrNotFound)
	_, err = ps.User(ctx, "junk")
	wantErr(t, "malformed", err, people.ErrNotFound)
}

// Ties within a role are broken by first name, then last name, then employee id.
func TestUserListTieBreaks(t *testing.T) {
	f := setup(t)
	ps := f.store.People()
	hash, _ := fastHasher.Hash("whatever long enough")
	add := func(emp, first, last string) {
		t.Helper()
		if _, err := ps.CreateUser(ctx, people.UserRecord{EmployeeID: emp, PasswordHash: hash, FirstName: first, LastName: last,
			OrgID: f.org1, Role: auth.RoleDriver, Mobile: "0811111111"}); err != nil {
			t.Fatal(err)
		}
	}
	add("t-a", "ขข", "กก") // later first name, earlier last name
	add("t-b", "กก", "ขข")
	add("t-d", "กก", "คค")  // same first name as t-b: last name decides
	add("t-z2", "งง", "จจ") // identical names: employee id decides
	add("t-z1", "งง", "จจ")
	us, _, err := ps.ListUsers(ctx, people.UserFilter{Search: "t-", Page: 1, PageSize: 50})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := userNames(us), []string{"t-b", "t-d", "t-a", "t-z1", "t-z2"}; !reflect.DeepEqual(got, want) {
		t.Errorf("order %v, want %v", got, want)
	}
}

func sortStrings(s []string) {
	for i := range s {
		for j := i + 1; j < len(s); j++ {
			if s[j] < s[i] {
				s[i], s[j] = s[j], s[i]
			}
		}
	}
}

func TestPeopleStoreCreateAndUpdate(t *testing.T) {
	f := setup(t)
	ps := f.store.People()
	hash, _ := fastHasher.Hash("first password")

	u, err := ps.CreateUser(ctx, people.UserRecord{EmployeeID: "9001", PasswordHash: hash, FirstName: "ใหม่", LastName: "คนใหม่",
		OrgID: f.org2, Role: auth.RoleApprover, Mobile: "0899999999"})
	if err != nil {
		t.Fatal(err)
	}
	if u.ID == "" || u.Org.ID != f.org2 || u.Org.Name != "ฝ่ายสอง" || u.Role != auth.RoleApprover || !u.MustChangePassword || !u.IsActive || u.Email != "" {
		t.Errorf("created: %+v", u)
	}
	svc := auth.NewService(f.store, fastHasher, clock.System{}, auth.Options{SessionTTL: time.Hour})
	sess, err := svc.Login(ctx, auth.LoginInput{EmployeeID: "9001", Password: "first password"})
	if err != nil || !sess.Account.MustChangePassword {
		t.Fatalf("login as the new user: %v", err)
	}
	if u2, err := ps.CreateUser(ctx, people.UserRecord{EmployeeID: "9002", PasswordHash: hash, FirstName: "ก", LastName: "ข", OrgID: f.org1,
		Role: auth.RoleUser, Mobile: "0811111111", Email: "k@x.co"}); err != nil || u2.Email != "k@x.co" {
		t.Errorf("with email: %+v %v", u2, err)
	}
	_, err = ps.CreateUser(ctx, people.UserRecord{EmployeeID: "9001", PasswordHash: hash, FirstName: "ก", LastName: "ข", OrgID: f.org1, Role: auth.RoleUser, Mobile: "0811111111"})
	if dupField(t, "same employee id", err) != "employee_id" {
		t.Error("wrong field")
	}
	_, err = ps.CreateUser(ctx, people.UserRecord{EmployeeID: "9003", PasswordHash: hash, FirstName: "ก", LastName: "ข", OrgID: noSuchID, Role: auth.RoleUser, Mobile: "0811111111"})
	var ve *apperr.ValidationError
	if !errors.As(err, &ve) || ve.Fields[0].Field != "organization_id" {
		t.Errorf("unknown organisation: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM users WHERE employee_id IN ('9003')`); n != 0 {
		t.Error("a refused create left a row")
	}

	// partial update, including setting and clearing the email
	first, mobile, email := "ชื่อใหม่", "0877777777", "new@x.co"
	role := auth.RoleDriver
	upd, err := ps.UpdateUser(ctx, u.ID, people.UserChanges{FirstName: &first, Mobile: &mobile, Email: &email, Role: &role, OrgID: &f.org1})
	if err != nil || upd.FirstName != first || upd.Mobile != mobile || upd.Email != email || upd.Role != auth.RoleDriver ||
		upd.Org.ID != f.org1 || upd.Org.Name != "ฝ่ายหนึ่ง" || upd.LastName != "คนใหม่" || upd.EmployeeID != "9001" || !upd.IsActive {
		t.Errorf("update: %+v %v", upd, err)
	}
	empty := ""
	if upd, err := ps.UpdateUser(ctx, u.ID, people.UserChanges{Email: &empty}); err != nil || upd.Email != "" {
		t.Errorf("clearing the email: %+v %v", upd, err)
	}
	if n := f.count(t, `SELECT count(*) FROM users WHERE id = $1::uuid AND email IS NULL`, u.ID); n != 1 {
		t.Error("cleared email must be NULL, not an empty string")
	}
	if upd, err := ps.UpdateUser(ctx, u.ID, people.UserChanges{FirstName: &first}); err != nil || upd.Mobile != mobile {
		t.Errorf("an update without email must leave it alone: %+v %v", upd, err)
	}
	_, err = ps.UpdateUser(ctx, u.ID, people.UserChanges{OrgID: strPtrTo(noSuchID)})
	if !errors.As(err, &ve) {
		t.Errorf("unknown organisation on update: %v", err)
	}
	_, err = ps.UpdateUser(ctx, noSuchID, people.UserChanges{FirstName: &first})
	wantErr(t, "missing user", err, people.ErrNotFound)

	// deactivating ends sessions and refuses new ones; reactivating does not resurrect them
	no, yes := false, true
	s1, _ := svc.Login(ctx, auth.LoginInput{EmployeeID: "9001", Password: "first password"})
	if _, err := svc.Authenticate(ctx, s1.Token); err != nil {
		t.Fatal(err)
	}
	if upd, err := ps.UpdateUser(ctx, u.ID, people.UserChanges{IsActive: &no}); err != nil || upd.IsActive {
		t.Fatalf("deactivate: %+v %v", upd, err)
	}
	if n := f.count(t, `SELECT count(*) FROM sessions WHERE user_id = $1::uuid`, u.ID); n != 0 {
		t.Errorf("%d sessions survived deactivation", n)
	}
	_, err = svc.Login(ctx, auth.LoginInput{EmployeeID: "9001", Password: "first password"})
	wantErr(t, "login while inactive", err, auth.ErrInvalidCredentials)
	if _, err := ps.UpdateUser(ctx, u.ID, people.UserChanges{IsActive: &yes}); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Authenticate(ctx, s1.Token)
	wantErr(t, "old session after reactivation", err, auth.ErrUnauthenticated)
	if _, err := svc.Login(ctx, auth.LoginInput{EmployeeID: "9001", Password: "first password"}); err != nil {
		t.Errorf("login after reactivation: %v", err)
	}
	// other users' sessions are untouched by deactivating someone else
	other, _ := svc.Login(ctx, auth.LoginInput{EmployeeID: "9002", Password: "first password"})
	if _, err := ps.UpdateUser(ctx, u.ID, people.UserChanges{IsActive: &no}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, other.Token); err != nil {
		t.Errorf("someone else's session ended: %v", err)
	}
	// a role change shows up on the very next request of an open session
	if _, err := ps.UpdateUser(ctx, u2ID(t, f, "9002"), people.UserChanges{Role: &role}); err != nil {
		t.Fatal(err)
	}
	if s, err := svc.Authenticate(ctx, other.Token); err != nil || s.Account.Role != auth.RoleDriver {
		t.Errorf("role not live: %+v %v", s.Account.Role, err)
	}
}

func strPtrTo(s string) *string { return &s }

func u2ID(t *testing.T, f *fixture, emp string) string {
	t.Helper()
	var id string
	if err := f.pool.QueryRow(ctx, `SELECT id::text FROM users WHERE employee_id = $1`, emp).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestPeopleStoreOrganizations(t *testing.T) {
	f := setup(t)
	ps := f.store.People()

	o, err := ps.CreateOrganization(ctx, people.OrganizationInput{Name: "กองใหม่", ShortName: "กม"})
	if err != nil || o.ID == "" || o.Name != "กองใหม่" || o.ShortName != "กม" {
		t.Fatalf("create: %+v %v", o, err)
	}
	if _, err := ps.CreateOrganization(ctx, people.OrganizationInput{Name: "กองใหม่", ShortName: "x"}); dupField(t, "duplicate name", err) != "name" {
		t.Error("wrong field")
	}
	list, err := ps.Organizations(ctx)
	names := []string{}
	for _, x := range list {
		names = append(names, x.Name)
	}
	if err != nil || !reflect.DeepEqual(names, []string{"กองใหม่", "ฝ่ายสอง", "ฝ่ายหนึ่ง"}) {
		t.Errorf("list (ordered by name): %v %v", names, err)
	}
	up, err := ps.UpdateOrganization(ctx, o.ID, people.OrganizationInput{Name: "กองเปลี่ยนชื่อ", ShortName: "กป"})
	if err != nil || up.ID != o.ID || up.Name != "กองเปลี่ยนชื่อ" || up.ShortName != "กป" {
		t.Errorf("update: %+v %v", up, err)
	}
	_, err = ps.UpdateOrganization(ctx, o.ID, people.OrganizationInput{Name: "ฝ่ายหนึ่ง", ShortName: "x"})
	if dupField(t, "rename onto an existing name", err) != "name" {
		t.Error("wrong field")
	}
	_, err = ps.UpdateOrganization(ctx, noSuchID, people.OrganizationInput{Name: "x", ShortName: "y"})
	wantErr(t, "missing", err, people.ErrNotFound)

	// renaming an organisation or a user does not rewrite old bookings: they keep their snapshot
	b := f.approved(t, slot(48))
	if _, err := ps.UpdateOrganization(ctx, f.org1, people.OrganizationInput{Name: "ฝ่ายหนึ่งชื่อใหม่", ShortName: "ฝน"}); err != nil {
		t.Fatal(err)
	}
	newName := "ชื่อใหม่"
	if _, err := ps.UpdateUser(ctx, f.user.UserID, people.UserChanges{FirstName: &newName}); err != nil {
		t.Fatal(err)
	}
	got := f.get(t, b.ID)
	if got.Requester.OrgName != "ฝ่ายหนึ่ง" || got.Requester.Name != "สมชาย ทดสอบ" {
		t.Errorf("booking snapshot changed: %+v", got.Requester)
	}
	// ... while a booking made afterwards uses the new names
	b2, err := f.svc.Create(ctx, f.user, booking.CreateInput{Details: slot(50)})
	if err != nil || !strings.HasPrefix(b2.Requester.Name, "ชื่อใหม่") || b2.Requester.OrgName != "ฝ่ายหนึ่งชื่อใหม่" {
		t.Errorf("new booking: %+v %v", b2.Requester, err)
	}
}
