package people

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"carbooking/internal/auth"
	"carbooking/internal/platform/apperr"
)

var ctx = context.Background()

const (
	uid  = "11111111-2222-3333-4444-555555555555"
	uid2 = "66666666-7777-8888-9999-000000000000"
	oid  = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
)

var admin = auth.Principal{UserID: uid, Role: auth.RoleAdmin}

type fakeStore struct {
	calls []string
	err   error
	user  User
	users []User
	total int
	orgs  []Organization

	gotFilter UserFilter
	gotRecord UserRecord
	gotID     string
	gotChange UserChanges
	gotOrg    OrganizationInput
}

func (s *fakeStore) ListUsers(_ context.Context, f UserFilter) ([]User, int, error) {
	s.calls, s.gotFilter = append(s.calls, "ListUsers"), f
	return s.users, s.total, s.err
}
func (s *fakeStore) User(_ context.Context, id string) (User, error) {
	s.calls, s.gotID = append(s.calls, "User"), id
	return s.user, s.err
}
func (s *fakeStore) CreateUser(_ context.Context, r UserRecord) (User, error) {
	s.calls, s.gotRecord = append(s.calls, "CreateUser"), r
	return s.user, s.err
}
func (s *fakeStore) UpdateUser(_ context.Context, id string, c UserChanges) (User, error) {
	s.calls, s.gotID, s.gotChange = append(s.calls, "UpdateUser"), id, c
	return s.user, s.err
}
func (s *fakeStore) Organizations(context.Context) ([]Organization, error) {
	s.calls = append(s.calls, "Organizations")
	return s.orgs, s.err
}
func (s *fakeStore) CreateOrganization(_ context.Context, in OrganizationInput) (Organization, error) {
	s.calls, s.gotOrg = append(s.calls, "CreateOrganization"), in
	return Organization{ID: oid}, s.err
}
func (s *fakeStore) UpdateOrganization(_ context.Context, id string, in OrganizationInput) (Organization, error) {
	s.calls, s.gotID, s.gotOrg = append(s.calls, "UpdateOrganization"), id, in
	return Organization{ID: id}, s.err
}

type fakeHasher struct{ err error }

func (h fakeHasher) Hash(pw string) (string, error)          { return "HASH(" + pw + ")", h.err }
func (fakeHasher) Verify(string, string) (bool, bool, error) { return false, false, nil }

func newSvc() (*Service, *fakeStore) {
	st := &fakeStore{}
	return NewService(st, fakeHasher{}), st
}

func str(s string) *string        { return &s }
func bl(b bool) *bool             { return &b }
func role(r auth.Role) *auth.Role { return &r }

func fields(t *testing.T, err error) []string {
	t.Helper()
	var ve *apperr.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("want a validation error, got %v", err)
	}
	var out []string
	for _, f := range ve.Fields {
		out = append(out, f.Field)
	}
	return out
}

func validNew() NewUser {
	return NewUser{EmployeeID: "1001", Password: "a long enough pw", FirstName: "สมชาย", LastName: "ใจดี",
		OrgID: oid, Role: auth.RoleUser, Mobile: "0812345678", Email: "a@b.co"}
}

func TestOnlyAdminsMayManagePeople(t *testing.T) {
	for _, r := range []auth.Role{auth.RoleUser, auth.RoleApprover, auth.RoleDriver, "hacker", ""} {
		svc, st := newSvc()
		p := auth.Principal{UserID: uid2, Role: r}
		_, e1 := svc.ListUsers(ctx, p, UserFilter{})
		_, e2 := svc.GetUser(ctx, p, uid)
		_, e3 := svc.CreateUser(ctx, p, validNew())
		_, e4 := svc.UpdateUser(ctx, p, uid, UserChanges{IsActive: bl(false)})
		_, e5 := svc.CreateOrganization(ctx, p, OrganizationInput{Name: "n", ShortName: "s"})
		_, e6 := svc.UpdateOrganization(ctx, p, oid, OrganizationInput{Name: "n", ShortName: "s"})
		for i, err := range []error{e1, e2, e3, e4, e5, e6} {
			if !errors.Is(err, auth.ErrForbidden) {
				t.Errorf("role %q call %d: %v", r, i, err)
			}
		}
		if len(st.calls) != 0 {
			t.Errorf("role %q reached the store: %v", r, st.calls)
		}
	}
}

func TestEveryoneMayListOrganizations(t *testing.T) {
	svc, st := newSvc()
	st.orgs = []Organization{{ID: oid, Name: "ฝ่าย"}}
	for _, r := range []auth.Role{auth.RoleUser, auth.RoleApprover, auth.RoleDriver, auth.RoleAdmin} {
		out, err := svc.ListOrganizations(ctx, auth.Principal{Role: r})
		if err != nil || len(out) != 1 {
			t.Errorf("%s: %v %v", r, out, err)
		}
	}
}

func TestMalformedIDsAreNotFound(t *testing.T) {
	svc, st := newSvc()
	for _, id := range []string{"", "nope", uid + "0", "x' OR '1'='1"} {
		_, e1 := svc.GetUser(ctx, admin, id)
		_, e2 := svc.UpdateUser(ctx, admin, id, UserChanges{IsActive: bl(true)})
		_, e3 := svc.UpdateOrganization(ctx, admin, id, OrganizationInput{Name: "n", ShortName: "s"})
		for i, err := range []error{e1, e2, e3} {
			if !errors.Is(err, ErrNotFound) {
				t.Errorf("%q call %d: %v", id, i, err)
			}
		}
	}
	if len(st.calls) != 0 {
		t.Errorf("store called: %v", st.calls)
	}
}

func TestCreateUser(t *testing.T) {
	svc, st := newSvc()
	in := validNew()
	in.EmployeeID, in.FirstName, in.LastName, in.Email = "  1001 ", " สมชาย ", " ใจดี ", " a@b.co "
	if _, err := svc.CreateUser(ctx, admin, in); err != nil {
		t.Fatal(err)
	}
	want := UserRecord{EmployeeID: "1001", PasswordHash: "HASH(a long enough pw)", FirstName: "สมชาย", LastName: "ใจดี",
		OrgID: oid, Role: auth.RoleUser, Mobile: "0812345678", Email: "a@b.co"}
	if st.gotRecord != want {
		t.Errorf("stored %+v\nwant   %+v", st.gotRecord, want)
	}
	if strings.Contains(st.gotRecord.PasswordHash, "a long enough pw") && !strings.HasPrefix(st.gotRecord.PasswordHash, "HASH(") {
		t.Error("plain password reached the store")
	}
	// email is optional
	in.Email = ""
	if _, err := svc.CreateUser(ctx, admin, in); err != nil || st.gotRecord.Email != "" {
		t.Errorf("no email: %v %+v", err, st.gotRecord)
	}

	for _, tc := range []struct {
		name string
		mut  func(*NewUser)
		want []string
	}{
		{"empty", func(u *NewUser) { *u = NewUser{} }, []string{"employee_id", "first_name", "last_name", "organization_id", "role", "mobile_number", "password"}},
		{"blank after trim", func(u *NewUser) { u.EmployeeID, u.FirstName = "  ", "\t" }, []string{"employee_id", "first_name"}},
		{"employee id 51", func(u *NewUser) { u.EmployeeID = strings.Repeat("9", 51) }, []string{"employee_id"}},
		{"name 101", func(u *NewUser) { u.LastName = strings.Repeat("ก", 101) }, []string{"last_name"}},
		{"org not a uuid", func(u *NewUser) { u.OrgID = "org1" }, []string{"organization_id"}},
		{"bad role", func(u *NewUser) { u.Role = "superuser" }, []string{"role"}},
		{"mobile 9 digits", func(u *NewUser) { u.Mobile = "081234567" }, []string{"mobile_number"}},
		{"mobile with dash", func(u *NewUser) { u.Mobile = "081-234-5678" }, []string{"mobile_number"}},
		{"mobile letters", func(u *NewUser) { u.Mobile = "08123456ab" }, []string{"mobile_number"}},
		{"short password", func(u *NewUser) { u.Password = "short" }, []string{"password"}},
		{"huge password", func(u *NewUser) { u.Password = strings.Repeat("a", 129) }, []string{"password"}},
		{"bad email", func(u *NewUser) { u.Email = "not-an-email" }, []string{"email"}},
	} {
		in := validNew()
		tc.mut(&in)
		n := len(st.calls)
		_, err := svc.CreateUser(ctx, admin, in)
		if got := fields(t, err); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: fields %v, want %v", tc.name, got, tc.want)
		}
		if len(st.calls) != n {
			t.Errorf("%s: reached the store", tc.name)
		}
	}

	st.err = &apperr.DuplicateError{Field: "employee_id"}
	if _, err := svc.CreateUser(ctx, admin, validNew()); !errors.Is(err, apperr.ErrDuplicate) {
		t.Errorf("duplicate lost: %v", err)
	}
	st.err = nil
	bad := NewService(st, fakeHasher{err: errors.New("boom")})
	if _, err := bad.CreateUser(ctx, admin, validNew()); err == nil || strings.Contains(err.Error(), "validation") {
		t.Errorf("hasher failure must be an internal error: %v", err)
	}
}

func TestEmailValidation(t *testing.T) {
	long254 := strings.Repeat("a", 254-len("@b.co")) + "@b.co"
	good := []string{long254, "a@b.co", "first.last@example.com", "a+tag@sub.example.org", "ผู้ใช้@example.com"}
	bad := []string{"a", "a@", "@b.co", "a@b", "Name <a@b.co>", "a@b.co, c@d.co", "a b@c.co", strings.Repeat("a", 250) + "@b.co", "<a@b.co>", "a" + long254}
	for _, e := range good {
		var v apperr.Collector
		checkEmail(&v, e)
		if v.Err() != nil {
			t.Errorf("%q refused", e)
		}
	}
	for _, e := range bad {
		var v apperr.Collector
		checkEmail(&v, e)
		if v.Err() == nil {
			t.Errorf("%q accepted", e)
		}
	}
}

func TestUpdateUser(t *testing.T) {
	svc, st := newSvc()
	other := uid2
	_, err := svc.UpdateUser(ctx, admin, other, UserChanges{
		FirstName: str(" ใหม่ "), LastName: str("นามสกุล"), OrgID: str(oid), Role: role(auth.RoleApprover),
		Mobile: str("0899999999"), Email: str(" x@y.co "), IsActive: bl(false),
	})
	if err != nil {
		t.Fatal(err)
	}
	c := st.gotChange
	if st.gotID != other || *c.FirstName != "ใหม่" || *c.Email != "x@y.co" || *c.Role != auth.RoleApprover || *c.IsActive {
		t.Errorf("change: %s %+v", st.gotID, c)
	}
	// clearing the email: a pointer to ""
	if _, err := svc.UpdateUser(ctx, admin, other, UserChanges{Email: str("")}); err != nil || st.gotChange.Email == nil || *st.gotChange.Email != "" {
		t.Errorf("clear email: %v %+v", err, st.gotChange)
	}
	// only given fields travel
	_, _ = svc.UpdateUser(ctx, admin, other, UserChanges{Mobile: str("0811111111")})
	if c := st.gotChange; c.FirstName != nil || c.Role != nil || c.IsActive != nil || c.Email != nil || c.OrgID != nil {
		t.Errorf("absent fields were set: %+v", c)
	}

	n := len(st.calls)
	_, err = svc.UpdateUser(ctx, admin, other, UserChanges{})
	if got := fields(t, err); !reflect.DeepEqual(got, []string{"changes"}) {
		t.Errorf("empty: %v", got)
	}
	_, err = svc.UpdateUser(ctx, admin, other, UserChanges{FirstName: str(" "), LastName: str(""), OrgID: str("x"), Role: role("boss"), Mobile: str("1"), Email: str("nope")})
	if got := fields(t, err); !reflect.DeepEqual(got, []string{"first_name", "last_name", "organization_id", "role", "mobile_number", "email"}) {
		t.Errorf("fields: %v", got)
	}
	if len(st.calls) != n {
		t.Error("invalid updates reached the store")
	}
}

// An administrator can never leave the system without an active administrator:
// the person making the change is one, so they may not remove themselves.
func TestAdminCannotLockThemselvesOut(t *testing.T) {
	svc, st := newSvc()
	n := len(st.calls)
	for name, c := range map[string]UserChanges{
		"deactivate self":    {IsActive: bl(false)},
		"demote to user":     {Role: role(auth.RoleUser)},
		"demote to approver": {Role: role(auth.RoleApprover)},
		"demote and rename":  {FirstName: str("x"), Role: role(auth.RoleDriver)},
	} {
		if _, err := svc.UpdateUser(ctx, admin, admin.UserID, c); !errors.Is(err, ErrSelfLockout) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(st.calls) != n {
		t.Error("a refused change reached the store")
	}
	// harmless self edits, and the same changes to someone else, are fine
	for name, c := range map[string]UserChanges{
		"rename self":             {FirstName: str("x")},
		"stay admin":              {Role: role(auth.RoleAdmin)},
		"stay active":             {IsActive: bl(true)},
		"change own organisation": {OrgID: str(oid)},
	} {
		if _, err := svc.UpdateUser(ctx, admin, admin.UserID, c); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, c := range map[string]UserChanges{"deactivate": {IsActive: bl(false)}, "demote": {Role: role(auth.RoleUser)}} {
		if _, err := svc.UpdateUser(ctx, admin, uid2, c); err != nil {
			t.Errorf("other user, %s: %v", name, err)
		}
	}
}

func TestUpdateProfile(t *testing.T) {
	svc, st := newSvc()
	me := auth.Principal{UserID: uid2, Role: auth.RoleUser}
	if _, err := svc.UpdateProfile(ctx, me, ProfileChanges{FirstName: str(" ก "), Mobile: str("0811111111"), Email: str("")}); err != nil {
		t.Fatal(err)
	}
	c := st.gotChange
	if st.gotID != uid2 || *c.FirstName != "ก" || *c.Mobile != "0811111111" || c.Email == nil || *c.Email != "" {
		t.Errorf("profile: %s %+v", st.gotID, c)
	}
	// a profile edit can never touch role, organisation or active flag
	if c.Role != nil || c.OrgID != nil || c.IsActive != nil || c.LastName != nil {
		t.Errorf("privileged fields set: %+v", c)
	}
	// any role may do it, but only for themselves: the id comes from the session
	for _, r := range []auth.Role{auth.RoleApprover, auth.RoleDriver, auth.RoleAdmin} {
		if _, err := svc.UpdateProfile(ctx, auth.Principal{UserID: uid, Role: r}, ProfileChanges{LastName: str("x")}); err != nil || st.gotID != uid {
			t.Errorf("%s: %v %s", r, err, st.gotID)
		}
	}
	n := len(st.calls)
	_, err := svc.UpdateProfile(ctx, me, ProfileChanges{})
	if got := fields(t, err); !reflect.DeepEqual(got, []string{"changes"}) {
		t.Errorf("empty: %v", got)
	}
	_, err = svc.UpdateProfile(ctx, me, ProfileChanges{FirstName: str(""), Mobile: str("12"), Email: str("x")})
	if got := fields(t, err); !reflect.DeepEqual(got, []string{"first_name", "mobile_number", "email"}) {
		t.Errorf("fields: %v", got)
	}
	if len(st.calls) != n {
		t.Error("invalid profile reached the store")
	}
}

func TestListUsers(t *testing.T) {
	svc, st := newSvc()
	st.users, st.total = []User{{ID: uid}}, 41
	page, err := svc.ListUsers(ctx, admin, UserFilter{Search: "  สม ", Role: auth.RoleDriver, OrgID: oid, Active: bl(true)})
	if err != nil || page.Page != 1 || page.PageSize != DefaultPageSize || page.Total != 41 || len(page.Items) != 1 {
		t.Fatalf("%+v %v", page, err)
	}
	if f := st.gotFilter; f.Search != "สม" || f.Page != 1 || f.PageSize != 20 || f.Role != auth.RoleDriver || f.OrgID != oid || f.Active == nil || !*f.Active {
		t.Errorf("filter: %+v", f)
	}
	if _, err := svc.ListUsers(ctx, admin, UserFilter{Page: 3, PageSize: MaxPageSize}); err != nil {
		t.Errorf("max page size refused: %v", err)
	}
	if _, err := svc.ListUsers(ctx, admin, UserFilter{Search: strings.Repeat("ก", 100)}); err != nil {
		t.Errorf("a 100-character search was refused: %v", err)
	}
	n := len(st.calls)
	_, err = svc.ListUsers(ctx, admin, UserFilter{Page: -1, PageSize: 101, Search: strings.Repeat("ก", 101), Role: "x", OrgID: "y"})
	if got := fields(t, err); !reflect.DeepEqual(got, []string{"page", "page_size", "q", "role", "organization_id"}) {
		t.Errorf("fields: %v", got)
	}
	_, err = svc.ListUsers(ctx, admin, UserFilter{PageSize: -5})
	fields(t, err)
	if len(st.calls) != n {
		t.Error("invalid listing reached the store")
	}
}

func TestOrganizations(t *testing.T) {
	svc, st := newSvc()
	if _, err := svc.CreateOrganization(ctx, admin, OrganizationInput{Name: "  ฝ่ายใหม่ ", ShortName: " ฝม "}); err != nil || st.gotOrg != (OrganizationInput{Name: "ฝ่ายใหม่", ShortName: "ฝม"}) {
		t.Errorf("create: %v %+v", err, st.gotOrg)
	}
	if o, err := svc.UpdateOrganization(ctx, admin, oid, OrganizationInput{Name: "ชื่อใหม่", ShortName: "ช"}); err != nil || o.ID != oid || st.gotID != oid {
		t.Errorf("update: %v %+v", err, o)
	}
	n := len(st.calls)
	for _, in := range []OrganizationInput{{}, {Name: " ", ShortName: "x"}, {Name: strings.Repeat("ก", 201), ShortName: "x"}, {Name: "n", ShortName: strings.Repeat("ก", 101)}} {
		_, e1 := svc.CreateOrganization(ctx, admin, in)
		_, e2 := svc.UpdateOrganization(ctx, admin, oid, in)
		fields(t, e1)
		fields(t, e2)
	}
	if len(st.calls) != n {
		t.Error("invalid organisation reached the store")
	}
	if _, err := svc.CreateOrganization(ctx, admin, OrganizationInput{Name: strings.Repeat("ก", 200), ShortName: strings.Repeat("ก", 100)}); err != nil {
		t.Errorf("boundary values refused: %v", err)
	}
	st.err = &apperr.DuplicateError{Field: "name"}
	if _, err := svc.CreateOrganization(ctx, admin, OrganizationInput{Name: "n", ShortName: "s"}); !errors.Is(err, apperr.ErrDuplicate) {
		t.Errorf("duplicate lost: %v", err)
	}
}
