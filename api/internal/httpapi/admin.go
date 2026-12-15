package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"carbooking/internal/auth"
	"carbooking/internal/booking"
	"carbooking/internal/fleet"
	"carbooking/internal/people"
)

// FleetAPI is what the HTTP layer needs from *fleet.Service.
type FleetAPI interface {
	List(ctx context.Context, p auth.Principal, f fleet.Filter) ([]fleet.Vehicle, error)
	Get(ctx context.Context, p auth.Principal, id string) (fleet.Vehicle, error)
	Create(ctx context.Context, p auth.Principal, in fleet.NewVehicle) (fleet.Vehicle, error)
	Update(ctx context.Context, p auth.Principal, id string, c fleet.Changes) (fleet.Vehicle, error)
	Delete(ctx context.Context, p auth.Principal, id string) error
}

// PeopleAPI is what the HTTP layer needs from *people.Service.
type PeopleAPI interface {
	ListUsers(ctx context.Context, p auth.Principal, f people.UserFilter) (people.UserPage, error)
	GetUser(ctx context.Context, p auth.Principal, id string) (people.User, error)
	CreateUser(ctx context.Context, p auth.Principal, in people.NewUser) (people.User, error)
	UpdateUser(ctx context.Context, p auth.Principal, id string, c people.UserChanges) (people.User, error)
	UpdateProfile(ctx context.Context, p auth.Principal, c people.ProfileChanges) (people.User, error)
	ListOrganizations(ctx context.Context, p auth.Principal) ([]people.Organization, error)
	CreateOrganization(ctx context.Context, p auth.Principal, in people.OrganizationInput) (people.Organization, error)
	UpdateOrganization(ctx context.Context, p auth.Principal, id string, in people.OrganizationInput) (people.Organization, error)
}

func (s *server) registerFleetRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/vehicles", s.authed(s.listVehicles))
	mux.HandleFunc("POST /api/v1/vehicles", s.authed(s.createVehicle))
	mux.HandleFunc("GET /api/v1/vehicles/{vehicleId}", s.authed(s.getVehicle))
	mux.HandleFunc("PATCH /api/v1/vehicles/{vehicleId}", s.authed(s.updateVehicle))
	mux.HandleFunc("DELETE /api/v1/vehicles/{vehicleId}", s.authed(s.deleteVehicle))
}

func (s *server) registerPeopleRoutes(mux *http.ServeMux) {
	mux.HandleFunc("PATCH /api/v1/auth/me", s.authed(s.updateMe))
	mux.HandleFunc("GET /api/v1/users", s.authed(s.listUsers))
	mux.HandleFunc("POST /api/v1/users", s.authed(s.createUser))
	mux.HandleFunc("GET /api/v1/users/{userId}", s.authed(s.getUser))
	mux.HandleFunc("PATCH /api/v1/users/{userId}", s.authed(s.updateUser))
	mux.HandleFunc("GET /api/v1/organizations", s.authed(s.listOrganizations))
	mux.HandleFunc("POST /api/v1/organizations", s.authed(s.createOrganization))
	mux.HandleFunc("PATCH /api/v1/organizations/{organizationId}", s.authed(s.updateOrganization))
}

// ------------------------------------------------------------------ shapes

type vehicleJSON struct {
	ID           string      `json:"id"`
	Plate        string      `json:"plate"`
	VehicleType  string      `json:"vehicle_type"`
	Seats        int         `json:"seats"`
	Status       string      `json:"status"`
	LastOdometer json.Number `json:"last_odometer"`
}

func toVehicleJSON(v fleet.Vehicle) vehicleJSON {
	return vehicleJSON{ID: v.ID, Plate: v.Plate, VehicleType: v.Type, Seats: v.Seats, Status: string(v.Status), LastOdometer: odoOut(v.LastOdometer)}
}

func toUserJSON(u people.User) userJSON {
	return userJSON{
		ID: u.ID, EmployeeID: u.EmployeeID, FirstName: u.FirstName, LastName: u.LastName,
		Organization: toOrgJSON(u.Org), Role: string(u.Role), MobileNumber: u.Mobile, Email: strPtr(u.Email),
		IsActive: u.IsActive, MustChangePassword: u.MustChangePassword, CreatedAt: u.CreatedAt.UTC().Format(timeLayout),
	}
}

func toOrgJSON(o people.Organization) orgJSON {
	return orgJSON{ID: o.ID, Name: o.Name, ShortName: o.ShortName}
}

const timeLayout = "2006-01-02T15:04:05Z07:00"

// nullableString tells "field absent" from "field is null" (= clear it):
// encoding/json only calls UnmarshalJSON when the key is present, and
// unmarshalling null into a string leaves it empty.
type nullableString struct {
	set bool
	val string
}

func (n *nullableString) UnmarshalJSON(b []byte) error {
	n.set = true
	return json.Unmarshal(b, &n.val)
}

// clearable returns nil when the field was absent, else a pointer to the new
// value ("" when it was null: the domain reads "" as "clear").
func (n nullableString) clearable() *string {
	if !n.set {
		return nil
	}
	return &n.val
}

// strictBool parses "true" / "false" only.
func strictBool(s string) (bool, bool) {
	switch s {
	case "true":
		return true, true
	case "false":
		return false, true
	}
	return false, false
}

func intParam(q url.Values, field string, v *validator) int {
	raw := q.Get(field)
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(raw)
	switch {
	case err != nil:
		v.add(field, "must be a whole number")
	case n < 1:
		// 0 means "absent" to the service, so an explicit 0 must be refused here.
		v.add(field, "must be at least 1")
	}
	return n
}

func roleOf(s *string) *auth.Role {
	if s == nil {
		return nil
	}
	r := auth.Role(*s)
	return &r
}

// ---------------------------------------------------------------- vehicles

func (s *server) listVehicles(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	q := r.URL.Query()
	out, err := s.fleet.List(r.Context(), sess.Account.Principal(), fleet.Filter{Search: q.Get("q"), Status: fleet.Status(q.Get("status"))})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	items := make([]vehicleJSON, len(out))
	for i, v := range out {
		items[i] = toVehicleJSON(v)
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *server) getVehicle(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	v, err := s.fleet.Get(r.Context(), sess.Account.Principal(), r.PathValue("vehicleId"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toVehicleJSON(v))
}

func (s *server) createVehicle(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	var body struct {
		Plate        string      `json:"plate"`
		VehicleType  string      `json:"vehicle_type"`
		Seats        *int        `json:"seats"`
		Status       string      `json:"status"`
		LastOdometer *odometerIn `json:"last_odometer"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	v := &validator{}
	in := fleet.NewVehicle{Plate: body.Plate, Type: body.VehicleType, Status: fleet.Status(body.Status)}
	if body.Seats == nil {
		v.add("seats", "required")
	} else {
		in.Seats = *body.Seats
	}
	if body.LastOdometer != nil {
		in.LastOdometer = booking.Odometer(*body.LastOdometer)
	}
	if err := v.err(); err != nil {
		s.fail(w, r, err)
		return
	}
	out, err := s.fleet.Create(r.Context(), sess.Account.Principal(), in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toVehicleJSON(out))
}

func (s *server) updateVehicle(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	var body struct {
		Plate       *string `json:"plate"`
		VehicleType *string `json:"vehicle_type"`
		Seats       *int    `json:"seats"`
		Status      *string `json:"status"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	c := fleet.Changes{Plate: body.Plate, Type: body.VehicleType, Seats: body.Seats}
	if body.Status != nil {
		st := fleet.Status(*body.Status)
		c.Status = &st
	}
	out, err := s.fleet.Update(r.Context(), sess.Account.Principal(), r.PathValue("vehicleId"), c)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toVehicleJSON(out))
}

func (s *server) deleteVehicle(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if err := s.fleet.Delete(r.Context(), sess.Account.Principal(), r.PathValue("vehicleId")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ------------------------------------------------------------------- users

func (s *server) listUsers(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	q := r.URL.Query()
	v := &validator{}
	f := people.UserFilter{
		Search: q.Get("q"), Role: auth.Role(q.Get("role")), OrgID: q.Get("organization_id"),
		Page: intParam(q, "page", v), PageSize: intParam(q, "page_size", v),
	}
	if raw := q.Get("is_active"); raw != "" {
		b, ok := strictBool(raw)
		if !ok {
			v.add("is_active", "must be true or false")
		}
		f.Active = &b
	}
	if err := v.err(); err != nil {
		s.fail(w, r, err)
		return
	}
	page, err := s.people.ListUsers(r.Context(), sess.Account.Principal(), f)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := struct {
		Items    []userJSON `json:"items"`
		Page     int        `json:"page"`
		PageSize int        `json:"page_size"`
		Total    int        `json:"total"`
	}{make([]userJSON, len(page.Items)), page.Page, page.PageSize, page.Total}
	for i, u := range page.Items {
		out.Items[i] = toUserJSON(u)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) getUser(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	u, err := s.people.GetUser(r.Context(), sess.Account.Principal(), r.PathValue("userId"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toUserJSON(u))
}

func (s *server) createUser(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	var body struct {
		EmployeeID     string  `json:"employee_id"`
		Password       string  `json:"password"`
		FirstName      string  `json:"first_name"`
		LastName       string  `json:"last_name"`
		OrganizationID string  `json:"organization_id"`
		Role           string  `json:"role"`
		MobileNumber   string  `json:"mobile_number"`
		Email          *string `json:"email"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	in := people.NewUser{
		EmployeeID: body.EmployeeID, Password: body.Password, FirstName: body.FirstName, LastName: body.LastName,
		OrgID: body.OrganizationID, Role: auth.Role(body.Role), Mobile: body.MobileNumber,
	}
	if body.Email != nil {
		in.Email = *body.Email
	}
	u, err := s.people.CreateUser(r.Context(), sess.Account.Principal(), in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toUserJSON(u))
}

func (s *server) updateUser(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	var body struct {
		FirstName      *string        `json:"first_name"`
		LastName       *string        `json:"last_name"`
		OrganizationID *string        `json:"organization_id"`
		Role           *string        `json:"role"`
		MobileNumber   *string        `json:"mobile_number"`
		Email          nullableString `json:"email"`
		IsActive       *bool          `json:"is_active"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	u, err := s.people.UpdateUser(r.Context(), sess.Account.Principal(), r.PathValue("userId"), people.UserChanges{
		FirstName: body.FirstName, LastName: body.LastName, OrgID: body.OrganizationID, Role: roleOf(body.Role),
		Mobile: body.MobileNumber, Email: body.Email.clearable(), IsActive: body.IsActive,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toUserJSON(u))
}

func (s *server) updateMe(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	var body struct {
		FirstName    *string        `json:"first_name"`
		LastName     *string        `json:"last_name"`
		MobileNumber *string        `json:"mobile_number"`
		Email        nullableString `json:"email"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	u, err := s.people.UpdateProfile(r.Context(), sess.Account.Principal(), people.ProfileChanges{
		FirstName: body.FirstName, LastName: body.LastName, Mobile: body.MobileNumber, Email: body.Email.clearable(),
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, meJSON{User: toUserJSON(u), CSRFToken: sess.CSRF})
}

// ----------------------------------------------------------- organisations

func (s *server) listOrganizations(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	orgs, err := s.people.ListOrganizations(r.Context(), sess.Account.Principal())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := make([]orgJSON, len(orgs))
	for i, o := range orgs {
		out[i] = toOrgJSON(o)
	}
	writeJSON(w, http.StatusOK, out)
}

type orgBody struct {
	Name      string `json:"name"`
	ShortName string `json:"short_name"`
}

func (s *server) createOrganization(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	var body orgBody
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	o, err := s.people.CreateOrganization(r.Context(), sess.Account.Principal(), people.OrganizationInput{Name: body.Name, ShortName: body.ShortName})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toOrgJSON(o))
}

func (s *server) updateOrganization(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	var body orgBody
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	o, err := s.people.UpdateOrganization(r.Context(), sess.Account.Principal(), r.PathValue("organizationId"), people.OrganizationInput{Name: body.Name, ShortName: body.ShortName})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toOrgJSON(o))
}
