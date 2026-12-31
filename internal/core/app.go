// Package core implements PocketBase-compatible collections, records and auth
// on top of the storage layer.
package core

import (
	"errors"
	"sync"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/blobstore"
	"github.com/suprim-corp/dynamo-base/internal/mailer"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

const (
	DateLayout           = "2006-01-02 15:04:05.000Z"
	DefaultPerPage       = 30
	MaxPerPage           = 1000
	SuperusersCollection = "_superusers"
)

var (
	ErrNotFound           = store.ErrNotFound
	ErrConflict           = store.ErrConflict
	ErrRecordModified     = store.ErrRecordModified
	ErrForbidden          = errors.New("forbidden")
	ErrAuth               = errors.New("failed to authenticate")
	ErrInvalidToken       = errors.New("invalid or expired token")
	ErrMailNotConfigured  = errors.New("mail delivery is not configured")
	ErrMailDelivery       = errors.New("mail delivery failed")
	ErrInvalidOTP         = errors.New("invalid or expired OTP")
	ErrInvalidTOTP        = errors.New("invalid TOTP code")
	ErrInvalidMFA         = errors.New("invalid or expired MFA session")
	ErrMFADifferentMethod = errors.New("a different authentication method is required")
	ErrTOTPNotConfigured  = errors.New("TOTP is not configured")
	ErrOTPNotConfigured   = errors.New("OTP is not configured")
)

// MFARequiredError is returned after a valid first authentication factor when
// the collection requires a second factor.
type MFARequiredError struct {
	MfaID string
}

func (e *MFARequiredError) Error() string { return "mfa required" }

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
	st            store.Store
	blobs         blobstore.Store
	realtime      *RealtimeBroker
	mail          mailer.Mailer
	mailTemplates *mailer.Templates
	appName       string
	appURL        string
	authPolicy    AuthPolicy
	authMu        sync.Mutex
	authRate      map[string][]time.Time
	authCooldown  map[string]time.Time
	totpKey       []byte
	otpPepper     []byte
	otpGenerator  func(int) string
}

// New creates an App backed by the provided store.
func New(st store.Store) *App {
	return &App{
		st:            st,
		realtime:      newRealtimeBroker(),
		mailTemplates: mailer.DefaultTemplates(),
		appName:       defaultAppName,
		appURL:        defaultAppURL,
		authRate:      map[string][]time.Time{},
		authCooldown:  map[string]time.Time{},
	}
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

// SetMailer configures outgoing account mail. Nil disables mail delivery.
func (a *App) SetMailer(m mailer.Mailer) {
	a.mail = m
}

// SetTOTPKey configures the 32-byte key used to encrypt TOTP secrets at rest.
func (a *App) SetTOTPKey(key []byte) {
	a.totpKey = append([]byte(nil), key...)
}

// TOTPConfigured reports whether TOTP secret encryption is configured.
func (a *App) TOTPConfigured() bool {
	return len(a.totpKey) == 32
}

// SetOTPPepper configures the server-side key used to HMAC OTP codes at rest.
func (a *App) SetOTPPepper(pepper []byte) {
	a.otpPepper = append([]byte(nil), pepper...)
}

// OTPConfigured reports whether OTP code hashing key material is configured.
func (a *App) OTPConfigured() bool {
	return len(a.otpPepper) >= 32
}

// SetOTPGenerator overrides the numeric OTP generator (tests and tooling).
func (a *App) SetOTPGenerator(fn func(int) string) {
	a.otpGenerator = fn
}

// SetMailTemplates configures the rendered auth email templates.
func (a *App) SetMailTemplates(t *mailer.Templates) {
	if t == nil {
		t = mailer.DefaultTemplates()
	}
	a.mailTemplates = t
}

// SetAppInfo configures the app name and base URL exposed to templates.
func (a *App) SetAppInfo(name, appURL string) {
	if name != "" {
		a.appName = name
	}
	if appURL != "" {
		a.appURL = appURL
	}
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
