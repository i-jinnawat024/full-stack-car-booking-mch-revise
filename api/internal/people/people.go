// Package people manages user accounts and organisations: the admin screens
// (list, add, edit, deactivate) and a user's own profile. Passwords are only
// set here at creation; changing and resetting them is the auth package's job.
package people

import (
	"context"
	"errors"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"carbooking/internal/auth"
	"carbooking/internal/platform/apperr"
)

var (
	// ErrNotFound: no such user or organisation (also for a malformed id).
	ErrNotFound = errors.New("not found")
	// ErrSelfLockout: an administrator tried to deactivate or demote themselves.
	// Refusing this guarantees at least one active administrator always remains:
	// whoever makes a change is, by definition, an active administrator.
	ErrSelfLockout = errors.New("an administrator cannot deactivate or demote themselves")
)

type Organization struct {
	ID        string
	Name      string // full name
	ShortName string // for the printed form
}

type OrganizationInput struct{ Name, ShortName string }

type User struct {
	ID                 string
	EmployeeID         string
	FirstName          string
	LastName           string
	Org                Organization
	Role               auth.Role
	Mobile             string
	Email              string // empty = none
	IsActive           bool
	MustChangePassword bool
	CreatedAt          time.Time
}

type NewUser struct {
	EmployeeID string
	Password   string // plain; hashed by the service, never stored or returned
	FirstName  string
	LastName   string
	OrgID      string
	Role       auth.Role
	Mobile     string
	Email      string
}

// UserRecord is what the store inserts: NewUser with the password hashed. New
// users always start with must_change_password = true.
type UserRecord struct {
	EmployeeID   string
	PasswordHash string
	FirstName    string
	LastName     string
	OrgID        string
	Role         auth.Role
	Mobile       string
	Email        string
}

// UserChanges is an admin's partial edit: nil fields are left alone. A pointer
// to "" in Email clears the address.
type UserChanges struct {
	FirstName *string
	LastName  *string
	OrgID     *string
	Role      *auth.Role
	Mobile    *string
	Email     *string
	IsActive  *bool
}

func (c UserChanges) empty() bool { return c == UserChanges{} }

// ProfileChanges is what users may edit about themselves.
type ProfileChanges struct {
	FirstName *string
	LastName  *string
	Mobile    *string
	Email     *string // pointer to "" clears
}

type UserFilter struct {
	Search   string // name, employee id or organisation name
	Role     auth.Role
	OrgID    string
	Active   *bool
	Page     int // 1-based
	PageSize int
}

type UserPage struct {
	Items    []User
	Page     int
	PageSize int
	Total    int
}

// Store is implemented by the Postgres adapter.
//   - User, UpdateUser, UpdateOrganization return ErrNotFound when the row is missing.
//   - CreateUser / UpdateUser return *apperr.DuplicateError{Field: "employee_id"} for a taken
//     employee id, and a validation error on "organization_id" for an unknown organisation.
//   - UpdateUser ends all of the user's sessions when it sets is_active = false.
//   - CreateOrganization / UpdateOrganization return *apperr.DuplicateError{Field: "name"}.
//   - ListUsers orders by role (approver, admin, user, driver), then name, and
//     returns the total number of matches ignoring paging.
type Store interface {
	ListUsers(ctx context.Context, f UserFilter) ([]User, int, error)
	User(ctx context.Context, id string) (User, error)
	CreateUser(ctx context.Context, r UserRecord) (User, error)
	UpdateUser(ctx context.Context, id string, c UserChanges) (User, error)

	Organizations(ctx context.Context) ([]Organization, error) // ordered by name
	CreateOrganization(ctx context.Context, in OrganizationInput) (Organization, error)
	UpdateOrganization(ctx context.Context, id string, in OrganizationInput) (Organization, error)
}

type Service struct {
	store  Store
	hasher auth.PasswordHasher
}

func NewService(store Store, hasher auth.PasswordHasher) *Service {
	return &Service{store: store, hasher: hasher}
}

func requireAdmin(p auth.Principal) error {
	if p.Role != auth.RoleAdmin {
		return auth.ErrForbidden
	}
	return nil
}

// ------------------------------------------------------------------- users

const (
	DefaultPageSize = 20
	MaxPageSize     = 100
)

func (s *Service) ListUsers(ctx context.Context, p auth.Principal, f UserFilter) (UserPage, error) {
	if err := requireAdmin(p); err != nil {
		return UserPage{}, err
	}
	var v apperr.Collector
	if f.Page == 0 {
		f.Page = 1
	}
	if f.Page < 1 {
		v.Add("page", "must be 1 or more")
	}
	if f.PageSize == 0 {
		f.PageSize = DefaultPageSize
	}
	if f.PageSize < 1 || f.PageSize > MaxPageSize {
		v.Add("page_size", "must be between 1 and 100")
	}
	f.Search = strings.TrimSpace(f.Search)
	if utf8.RuneCountInString(f.Search) > 100 {
		v.Add("q", "too long")
	}
	if f.Role != "" && !validRole(f.Role) {
		v.Add("role", "must be user, approver, admin or driver")
	}
	if f.OrgID != "" && !apperr.IsUUID(f.OrgID) {
		v.Add("organization_id", "must be a UUID")
	}
	if err := v.Err(); err != nil {
		return UserPage{}, err
	}
	items, total, err := s.store.ListUsers(ctx, f)
	if err != nil {
		return UserPage{}, err
	}
	return UserPage{Items: items, Page: f.Page, PageSize: f.PageSize, Total: total}, nil
}

func (s *Service) GetUser(ctx context.Context, p auth.Principal, id string) (User, error) {
	if err := requireAdmin(p); err != nil {
		return User{}, err
	}
	if !apperr.IsUUID(id) {
		return User{}, ErrNotFound
	}
	return s.store.User(ctx, id)
}

func (s *Service) CreateUser(ctx context.Context, p auth.Principal, in NewUser) (User, error) {
	if err := requireAdmin(p); err != nil {
		return User{}, err
	}
	in.EmployeeID = strings.TrimSpace(in.EmployeeID)
	in.FirstName, in.LastName = strings.TrimSpace(in.FirstName), strings.TrimSpace(in.LastName)
	in.Email = strings.TrimSpace(in.Email)
	var v apperr.Collector
	checkText(&v, "employee_id", in.EmployeeID, 50)
	checkText(&v, "first_name", in.FirstName, 100)
	checkText(&v, "last_name", in.LastName, 100)
	checkOrgID(&v, in.OrgID)
	checkRole(&v, in.Role)
	checkMobile(&v, in.Mobile)
	checkEmail(&v, in.Email)
	if err := auth.ValidatePassword(in.Password); err != nil {
		v.Add("password", err.Error())
	}
	if err := v.Err(); err != nil {
		return User{}, err
	}
	hash, err := s.hasher.Hash(in.Password)
	if err != nil {
		return User{}, err
	}
	return s.store.CreateUser(ctx, UserRecord{
		EmployeeID: in.EmployeeID, PasswordHash: hash, FirstName: in.FirstName, LastName: in.LastName,
		OrgID: in.OrgID, Role: in.Role, Mobile: in.Mobile, Email: in.Email,
	})
}

// UpdateUser is the admin edit. Changing role or organisation, or deactivating,
// never touches existing bookings (they keep their snapshots); deactivating ends
// the user's sessions. Role changes take effect on the user's next request
// because sessions are looked up with the current account.
func (s *Service) UpdateUser(ctx context.Context, p auth.Principal, id string, c UserChanges) (User, error) {
	if err := requireAdmin(p); err != nil {
		return User{}, err
	}
	if !apperr.IsUUID(id) {
		return User{}, ErrNotFound
	}
	if c.empty() {
		return User{}, apperr.Invalid("changes", "nothing to change")
	}
	var v apperr.Collector
	trim := func(field string, ptr **string, max int) {
		if *ptr != nil {
			t := strings.TrimSpace(**ptr)
			*ptr = &t
			checkText(&v, field, t, max)
		}
	}
	trim("first_name", &c.FirstName, 100)
	trim("last_name", &c.LastName, 100)
	if c.OrgID != nil {
		checkOrgID(&v, *c.OrgID)
	}
	if c.Role != nil {
		checkRole(&v, *c.Role)
	}
	if c.Mobile != nil {
		checkMobile(&v, *c.Mobile)
	}
	if c.Email != nil {
		t := strings.TrimSpace(*c.Email)
		c.Email = &t
		checkEmail(&v, t)
	}
	if err := v.Err(); err != nil {
		return User{}, err
	}
	if id == p.UserID && ((c.IsActive != nil && !*c.IsActive) || (c.Role != nil && *c.Role != auth.RoleAdmin)) {
		return User{}, ErrSelfLockout
	}
	return s.store.UpdateUser(ctx, id, c)
}

// UpdateProfile lets a user edit their own name, mobile number and email. The
// edit does not change existing bookings: they hold snapshots.
func (s *Service) UpdateProfile(ctx context.Context, p auth.Principal, c ProfileChanges) (User, error) {
	if !apperr.IsUUID(p.UserID) {
		return User{}, ErrNotFound
	}
	if c == (ProfileChanges{}) {
		return User{}, apperr.Invalid("changes", "nothing to change")
	}
	var v apperr.Collector
	trim := func(field string, ptr **string, max int) {
		if *ptr != nil {
			t := strings.TrimSpace(**ptr)
			*ptr = &t
			checkText(&v, field, t, max)
		}
	}
	trim("first_name", &c.FirstName, 100)
	trim("last_name", &c.LastName, 100)
	if c.Mobile != nil {
		checkMobile(&v, *c.Mobile)
	}
	if c.Email != nil {
		t := strings.TrimSpace(*c.Email)
		c.Email = &t
		checkEmail(&v, t)
	}
	if err := v.Err(); err != nil {
		return User{}, err
	}
	return s.store.UpdateUser(ctx, p.UserID, UserChanges{
		FirstName: c.FirstName, LastName: c.LastName, Mobile: c.Mobile, Email: c.Email,
	})
}

// ----------------------------------------------------------- organisations

// ListOrganizations is open to every signed-in user: forms and filters need it.
func (s *Service) ListOrganizations(ctx context.Context, _ auth.Principal) ([]Organization, error) {
	return s.store.Organizations(ctx)
}

func (s *Service) CreateOrganization(ctx context.Context, p auth.Principal, in OrganizationInput) (Organization, error) {
	if err := requireAdmin(p); err != nil {
		return Organization{}, err
	}
	in, err := cleanOrg(in)
	if err != nil {
		return Organization{}, err
	}
	return s.store.CreateOrganization(ctx, in)
}

// UpdateOrganization renames an organisation. Existing bookings keep the name
// they were submitted with.
func (s *Service) UpdateOrganization(ctx context.Context, p auth.Principal, id string, in OrganizationInput) (Organization, error) {
	if err := requireAdmin(p); err != nil {
		return Organization{}, err
	}
	if !apperr.IsUUID(id) {
		return Organization{}, ErrNotFound
	}
	in, err := cleanOrg(in)
	if err != nil {
		return Organization{}, err
	}
	return s.store.UpdateOrganization(ctx, id, in)
}

func cleanOrg(in OrganizationInput) (OrganizationInput, error) {
	in.Name, in.ShortName = strings.TrimSpace(in.Name), strings.TrimSpace(in.ShortName)
	var v apperr.Collector
	checkText(&v, "name", in.Name, 200)
	checkText(&v, "short_name", in.ShortName, 100)
	return in, v.Err()
}

// -------------------------------------------------------------- validation

var mobileRE = regexp.MustCompile(`^[0-9]{10}$`)

func validRole(r auth.Role) bool {
	switch r {
	case auth.RoleUser, auth.RoleApprover, auth.RoleAdmin, auth.RoleDriver:
		return true
	}
	return false
}

func checkText(v *apperr.Collector, field, s string, max int) {
	switch n := utf8.RuneCountInString(s); {
	case n == 0:
		v.Add(field, "required")
	case n > max:
		v.Add(field, "too long")
	}
}

func checkOrgID(v *apperr.Collector, id string) {
	switch {
	case id == "":
		v.Add("organization_id", "required")
	case !apperr.IsUUID(id):
		v.Add("organization_id", "must be a UUID")
	}
}

func checkRole(v *apperr.Collector, r auth.Role) {
	if !validRole(r) {
		v.Add("role", "must be user, approver, admin or driver")
	}
}

func checkMobile(v *apperr.Collector, s string) {
	if !mobileRE.MatchString(s) {
		v.Add("mobile_number", "must be 10 digits")
	}
}

// checkEmail accepts "" (no email) or a plain address such as a@b.co: no
// display name, no angle brackets.
func checkEmail(v *apperr.Collector, s string) {
	if s == "" {
		return
	}
	if utf8.RuneCountInString(s) > 254 {
		v.Add("email", "too long")
		return
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || !strings.Contains(a.Address[strings.LastIndex(a.Address, "@"):], ".") {
		v.Add("email", "must be a valid email address")
	}
}
