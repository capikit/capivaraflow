// Package domain holds the core entities and pure business rules of capivaraflow.
// It performs no I/O and depends on no other internal package.
package domain

import (
	"errors"

	"github.com/google/uuid"
)

// NewID returns a time-ordered UUIDv7 string, portable across all databases.
func NewID() string {
	return uuid.Must(uuid.NewV7()).String()
}

// Common errors shared by services and stores.
var (
	ErrNotFound     = errors.New("not found")
	ErrConflict     = errors.New("conflict")
	ErrForbidden    = errors.New("forbidden")
	ErrUnauthorized = errors.New("unauthorized")
	ErrInvalid      = errors.New("invalid input")
	// ErrUnavailable: the server is about to restart (an update, for one) and takes
	// no new work that someone would wait for; trying again shortly works.
	ErrUnavailable = errors.New("the server is restarting; try again in a moment")
)

// ValidationError describes why an input was rejected.
type ValidationError struct {
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

func (e *ValidationError) Error() string {
	if e.Field != "" {
		return e.Field + ": " + e.Message
	}
	return e.Message
}

// Unwrap lets errors.Is(err, ErrInvalid) match validation errors.
func (e *ValidationError) Unwrap() error { return ErrInvalid }

// Invalid builds a ValidationError.
func Invalid(field, msg string) error { return &ValidationError{Field: field, Message: msg} }

// ErrOwner answers a change of role, or a removal, aimed at the owner of a
// workspace.
var ErrOwner = Invalid("role", "this person owns the workspace; their role changes, and they can be removed, once the owner passes it on to an admin")
