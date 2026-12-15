package settings

import (
	"context"
	"errors"
	"testing"

	"carbooking/internal/auth"
	"carbooking/internal/platform/apperr"
)

type fakeStore struct {
	val   Booking
	err   error
	calls int
}

func (s *fakeStore) Booking(context.Context) (Booking, error) { return s.val, s.err }
func (s *fakeStore) SetBooking(_ context.Context, b Booking) (Booking, error) {
	s.calls++
	if s.err != nil {
		return Booking{}, s.err
	}
	s.val = b
	return b, nil
}

var ctx = context.Background()

func TestAnyoneMayReadOnlyAdminMayWrite(t *testing.T) {
	st := &fakeStore{val: Booking{MinLeadWorkingDays: 2}}
	svc := NewService(st)
	if b, err := svc.Booking(ctx); err != nil || b.MinLeadWorkingDays != 2 {
		t.Errorf("read: %+v %v", b, err)
	}
	for _, r := range []auth.Role{auth.RoleUser, auth.RoleApprover, auth.RoleDriver, "x", ""} {
		if _, err := svc.UpdateBooking(ctx, auth.Principal{Role: r}, Booking{MinLeadWorkingDays: 5}); !errors.Is(err, auth.ErrForbidden) {
			t.Errorf("%q: %v", r, err)
		}
	}
	if st.calls != 0 || st.val.MinLeadWorkingDays != 2 {
		t.Error("a refused write reached the store")
	}
	b, err := svc.UpdateBooking(ctx, auth.Principal{Role: auth.RoleAdmin}, Booking{MinLeadWorkingDays: 5})
	if err != nil || b.MinLeadWorkingDays != 5 || st.val.MinLeadWorkingDays != 5 {
		t.Errorf("admin: %+v %v", b, err)
	}
}

func TestValidation(t *testing.T) {
	admin := auth.Principal{Role: auth.RoleAdmin}
	for _, tc := range []struct {
		n  int
		ok bool
	}{{0, true}, {1, true}, {365, true}, {-1, false}, {366, false}, {1 << 30, false}} {
		st := &fakeStore{}
		_, err := NewService(st).UpdateBooking(ctx, admin, Booking{MinLeadWorkingDays: tc.n})
		var ve *apperr.ValidationError
		switch {
		case tc.ok && err != nil:
			t.Errorf("%d refused: %v", tc.n, err)
		case !tc.ok && (!errors.As(err, &ve) || ve.Fields[0].Field != "min_lead.working_days"):
			t.Errorf("%d: %v", tc.n, err)
		case !tc.ok && st.calls != 0:
			t.Errorf("%d reached the store", tc.n)
		}
	}
	// a store failure comes back as is
	boom := errors.New("boom")
	if _, err := NewService(&fakeStore{err: boom}).UpdateBooking(ctx, admin, Booking{}); !errors.Is(err, boom) {
		t.Errorf("%v", err)
	}
	if _, err := NewService(&fakeStore{err: boom}).Booking(ctx); !errors.Is(err, boom) {
		t.Errorf("%v", err)
	}
}
