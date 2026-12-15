// Package apperr holds the error types that more than one domain package
// returns and that httpapi maps to the same response: invalid input, duplicate
// value, still-referenced row. Nothing here knows about HTTP.
package apperr

import (
	"errors"
	"regexp"
	"strings"
)

// Field is one invalid input field, e.g. {"passengers[2]", "must not be empty"}.
type Field struct {
	Field   string
	Message string
}

// ValidationError is returned for malformed input (VALIDATION_FAILED).
type ValidationError struct{ Fields []Field }

func (e *ValidationError) Error() string {
	parts := make([]string, len(e.Fields))
	for i, f := range e.Fields {
		parts[i] = f.Field + ": " + f.Message
	}
	return "validation failed: " + strings.Join(parts, "; ")
}

// Invalid is a ValidationError for a single field.
func Invalid(field, msg string) error {
	return &ValidationError{Fields: []Field{{Field: field, Message: msg}}}
}

// Collector gathers field errors so one response can report all of them.
type Collector struct{ fields []Field }

func (c *Collector) Add(field, msg string) { c.fields = append(c.fields, Field{field, msg}) }

// Err returns nil when nothing was added.
func (c *Collector) Err() error {
	if len(c.fields) == 0 {
		return nil
	}
	return &ValidationError{Fields: c.fields}
}

// ErrDuplicate: a unique value is already taken (DUPLICATE). Use errors.As on
// *DuplicateError to learn which field.
var ErrDuplicate = errors.New("already exists")

type DuplicateError struct{ Field string }

func (e *DuplicateError) Error() string { return e.Field + " already exists" }
func (e *DuplicateError) Unwrap() error { return ErrDuplicate }

// ErrInUse: the row is still referenced and cannot be deleted (IN_USE).
var ErrInUse = errors.New("still in use")

var uuidRE = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// IsUUID reports whether s is a canonical textual UUID.
func IsUUID(s string) bool { return uuidRE.MatchString(s) }
