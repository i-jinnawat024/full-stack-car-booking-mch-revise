package booking

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestWorkingDaysBetween(t *testing.T) {
	// 2026-12-14 is a Monday.
	tests := []struct {
		name     string
		from, to time.Time
		want     int
	}{
		{"same day", at(14, 9), at(14, 18), 0},
		{"mon -> tue", at(14, 9), at(15, 9), 1},
		{"mon -> fri", at(14, 9), at(18, 9), 4},
		{"fri -> sat", at(18, 9), at(19, 9), 0},
		{"fri -> mon", at(18, 9), at(21, 9), 1},
		{"thu -> sat counts only friday", at(17, 9), at(19, 9), 1},
		{"mon -> next mon", at(14, 9), at(21, 9), 5},
		{"uses bangkok date, not UTC: 00:30 ICT is still the previous UTC day",
			time.Date(2026, 12, 15, 0, 30, 0, 0, Bangkok), time.Date(2026, 12, 16, 8, 0, 0, 0, Bangkok), 1},
	}
	for _, tc := range tests {
		if got := WorkingDaysBetween(tc.from, tc.to); got != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestCheckStart(t *testing.T) {
	tests := []struct {
		name  string
		now   time.Time
		start time.Time
		lead  int
		want  error
	}{
		{"next working day is enough for lead 1", at(14, 10), at(15, 9), 1, nil},
		{"same day is too soon for lead 1", at(14, 10), at(14, 15), 1, ErrBookingTooSoon},
		{"friday booking for saturday is too soon", at(18, 10), at(19, 9), 1, ErrBookingTooSoon},
		{"friday booking for monday is fine", at(18, 10), at(21, 9), 1, nil},
		{"in the past", at(14, 10), at(14, 9), 1, ErrStartInPast},
		{"in the past even with lead 0", at(14, 10), at(14, 9), 0, ErrStartInPast},
		{"same day allowed when lead 0", at(14, 10), at(14, 15), 0, nil},
		{"lead 3 needs three working days", at(14, 10), at(16, 9), 3, ErrBookingTooSoon},
		{"lead 3 satisfied", at(14, 10), at(17, 9), 3, nil},
	}
	for _, tc := range tests {
		wantErr(t, tc.name, CheckStart(tc.now, tc.start, tc.lead), tc.want)
	}
}

func fieldsOf(err error) map[string]bool {
	var ve *ValidationError
	if !errors.As(err, &ve) {
		return nil
	}
	m := map[string]bool{}
	for _, f := range ve.Fields {
		m[f.Field] = true
	}
	return m
}

func TestDetailsValidate(t *testing.T) {
	if err := validDetails().Validate(); err != nil {
		t.Fatalf("valid details rejected: %v", err)
	}
	tests := []struct {
		name   string
		mutate func(*Details)
		field  string
	}{
		{"blank purpose", func(d *Details) { d.Purpose = "   " }, "purpose"},
		{"blank origin", func(d *Details) { d.Origin = "" }, "origin"},
		{"blank destination", func(d *Details) { d.Destination = "" }, "destination"},
		{"end before start", func(d *Details) { d.EndAt = d.StartAt.Add(-time.Hour) }, "end_at"},
		{"end equals start", func(d *Details) { d.EndAt = d.StartAt }, "end_at"},
		{"no passengers", func(d *Details) { d.Passengers = nil }, "passengers"},
		{"51 passengers", func(d *Details) { d.Passengers = make([]string, 51) }, "passengers"},
		{"empty passenger name", func(d *Details) { d.Passengers = []string{"a", " "} }, "passengers[1]"},
		{"overtime without detail", func(d *Details) { d.Overtime = Overtime{Requested: true} }, "overtime_compensation.detail"},
		{"purpose too long (counts characters, not bytes)", func(d *Details) { d.Purpose = strings.Repeat("ก", 501) }, "purpose"},
	}
	for _, tc := range tests {
		d := validDetails()
		tc.mutate(&d)
		if !fieldsOf(d.Validate())[tc.field] {
			t.Errorf("%s: expected an error on %q, got %v", tc.name, tc.field, d.Validate())
		}
	}

	d := validDetails()
	d.Purpose = strings.Repeat("ก", 500) // 1500 bytes in UTF-8, 500 characters: allowed
	d.Overtime = Overtime{Requested: true, Detail: "เบิกตามระเบียบ"}
	d.Passengers = make([]string, 50)
	for i := range d.Passengers {
		d.Passengers[i] = "x"
	}
	if err := d.Validate(); err != nil {
		t.Errorf("boundary values should be valid: %v", err)
	}
}
