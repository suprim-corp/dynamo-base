// Package core implements PocketBase-compatible collections, records and auth
// on top of the storage layer.
package core

import (
	"errors"

	"github.com/suprim-corp/dynamo-base/internal/blobstore"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

const (
	DateLayout           = "2006-01-02 15:04:05.000Z"
	DefaultPerPage       = 30
	MaxPerPage           = 1000
	SuperusersCollection = "_superusers"
)

var (
	ErrNotFound       = store.ErrNotFound
	ErrConflict       = store.ErrConflict
	ErrRecordModified = store.ErrRecordModified
	ErrForbidden      = errors.New("forbidden")
	ErrAuth           = errors.New("failed to authenticate")
)

// ForbiddenError is a forbidden access with a custom user-facing message.
// It unwraps to ErrForbidden.
type ForbiddenError struct {
	Message string
}

func (e *ForbiddenError) Error() string { return e.Message }
func (e *ForbiddenError) Unwrap() error { return ErrForbidden }

// ValidationError reports one or more field-level validation failures.
type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string { return "validation failed" }

func newValidationError() *ValidationError {
	return &ValidationError{Fields: map[string]string{}}
}

func (e *ValidationError) add(field, message string) {
	if _, exists := e.Fields[field]; !exists {
		e.Fields[field] = message
	}
}

func (e *ValidationError) empty() bool { return len(e.Fields) == 0 }

// Actor is the authenticated request context (nil for guests).
type Actor struct {
	Record      map[string]any
	Collection  map[string]any
	IsSuperuser bool
}

func (a *Actor) IsSuper() bool {
	return a != nil && a.IsSuperuser
}

func (a *Actor) AuthMap() map[string]any {
	if a == nil {
		return nil
	}
	return a.Record
}

// App is the service layer shared by HTTP handlers and the CLI.
type App struct {
	st       store.Store
	blobs    blobstore.Store
	realtime *RealtimeBroker
}

// New creates an App backed by the provided store.
func New(st store.Store) *App {
	return &App{st: st, realtime: newRealtimeBroker()}
}

// SetBlobStore configures the store used for record file binaries.
func (a *App) SetBlobStore(blobs blobstore.Store) {
	a.blobs = blobs
}

// BlobStore returns the configured file blob store (nil when disabled).
func (a *App) BlobStore() blobstore.Store {
	return a.blobs
}

// Realtime returns the in-process realtime subscription broker.
func (a *App) Realtime() *RealtimeBroker {
	return a.realtime
}

// ListResult is the PocketBase search response shape.
type ListResult struct {
	Page       int              `json:"page"`
	PerPage    int              `json:"perPage"`
	TotalItems int              `json:"totalItems"`
	TotalPages int              `json:"totalPages"`
	Items      []map[string]any `json:"items"`
	NextCursor string           `json:"nextCursor,omitempty"`
}
