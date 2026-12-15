package httpapi

import (
	"context"
	"net/http"

	"carbooking/internal/auth"
	"carbooking/internal/settings"
)

// SettingsAPI is what the HTTP layer needs from *settings.Service.
type SettingsAPI interface {
	Booking(ctx context.Context) (settings.Booking, error)
	UpdateBooking(ctx context.Context, p auth.Principal, b settings.Booking) (settings.Booking, error)
}

func (s *server) registerSettingsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/settings/booking", s.authed(s.getBookingSettings))
	mux.HandleFunc("PUT /api/v1/settings/booking", s.authed(s.putBookingSettings))
}

type bookingSettingsJSON struct {
	MinLead struct {
		WorkingDays int `json:"working_days"`
	} `json:"min_lead"`
}

func toSettingsJSON(b settings.Booking) bookingSettingsJSON {
	var out bookingSettingsJSON
	out.MinLead.WorkingDays = b.MinLeadWorkingDays
	return out
}

func (s *server) getBookingSettings(w http.ResponseWriter, r *http.Request, _ auth.Session) {
	b, err := s.settings.Booking(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toSettingsJSON(b))
}

// putBookingSettings replaces the value: both levels are required, so a typo in a
// key is a 400 (unknown fields are refused) rather than a silent no-op.
func (s *server) putBookingSettings(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	var body struct {
		MinLead *struct {
			WorkingDays *int `json:"working_days"`
		} `json:"min_lead"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	v := &validator{}
	var in settings.Booking
	switch {
	case body.MinLead == nil:
		v.add("min_lead", "required")
	case body.MinLead.WorkingDays == nil:
		v.add("min_lead.working_days", "required")
	default:
		in.MinLeadWorkingDays = *body.MinLead.WorkingDays
	}
	if err := v.err(); err != nil {
		s.fail(w, r, err)
		return
	}
	b, err := s.settings.UpdateBooking(r.Context(), sess.Account.Principal(), in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toSettingsJSON(b))
}
