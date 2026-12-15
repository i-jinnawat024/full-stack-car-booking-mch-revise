package booking

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"testing"
)

// These tests stop the Go code and api/db/migrations from drifting apart.

func readSchema(t *testing.T) string {
	t.Helper()
	// every migration in order: the schema is what they build together
	files, err := filepath.Glob("../../db/migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations found: %v", err)
	}
	sort.Strings(files)
	var b []byte
	for _, f := range files {
		c, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("cannot read %s: %v", f, err)
		}
		b = append(append(b, c...), '\n')
	}
	// drop SQL line comments so quotes or semicolons inside them cannot confuse the parsing
	return regexp.MustCompile(`--[^\n]*`).ReplaceAllString(string(b), "")
}

func enumValues(t *testing.T, sql, typ string) []string {
	t.Helper()
	m := regexp.MustCompile(`(?s)CREATE TYPE ` + typ + `\s+AS ENUM \((.*?)\);`).FindStringSubmatch(sql)
	if m == nil {
		t.Fatalf("enum %s not found in the migrations", typ)
	}
	var out []string
	for _, v := range regexp.MustCompile(`'([^']+)'`).FindAllStringSubmatch(m[1], -1) {
		out = append(out, v[1])
	}
	sort.Strings(out)
	return out
}

func TestTransitionsMatchSchema(t *testing.T) {
	sql := readSchema(t)
	block := regexp.MustCompile(`(?s)INSERT INTO booking_status_transitions \(.*?;`).FindString(sql)
	if block == "" {
		t.Fatal("booking_status_transitions INSERT not found")
	}
	var fromSQL []string
	for _, m := range regexp.MustCompile(`\('(\w+)',\s*'(\w+)'\)`).FindAllStringSubmatch(block, -1) {
		fromSQL = append(fromSQL, m[1]+" -> "+m[2])
	}
	var fromGo []string
	for _, tr := range Transitions() {
		fromGo = append(fromGo, string(tr[0])+" -> "+string(tr[1]))
	}
	sort.Strings(fromSQL)
	sort.Strings(fromGo)
	if !reflect.DeepEqual(fromSQL, fromGo) {
		t.Errorf("state machine differs from the migrations\n  sql: %v\n  go:  %v", fromSQL, fromGo)
	}
}

func TestEnumsMatchSchema(t *testing.T) {
	sql := readSchema(t)
	strs := func(in ...string) []string { sort.Strings(in); return in }

	statuses := strs(
		string(StatusPendingApproval), string(StatusApproved), string(StatusFleetRejected),
		string(StatusAssigned), string(StatusCompleted), string(StatusRejected), string(StatusCancelled))
	if got := enumValues(t, sql, "booking_status"); !reflect.DeepEqual(got, statuses) {
		t.Errorf("booking_status: sql %v, go %v", got, statuses)
	}

	events := strs(
		string(EventSubmitted), string(EventEdited), string(EventApproved), string(EventRejected),
		string(EventFleetRejected), string(EventResubmitted), string(EventAssigned),
		string(EventReassigned), string(EventCancelled), string(EventCompleted))
	if got := enumValues(t, sql, "booking_event_type"); !reflect.DeepEqual(got, events) {
		t.Errorf("booking_event_type: sql %v, go %v", got, events)
	}
}
