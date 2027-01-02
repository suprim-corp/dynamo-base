// Package core implements PocketBase-compatible collections, records and auth
// on top of the storage layer.
package core

import (
	"errors"
	"net/http"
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
	ErrNotFound              = store.ErrNotFound
	ErrConflict              = store.ErrConflict
	ErrRecordModified        = store.ErrRecordModified
	ErrForbidden             = errors.New("forbidden")
	ErrAuth                  = errors.New("failed to authenticate")
	ErrInvalidToken          = errors.New("invalid or expired token")
	ErrMailNotConfigured     = errors.New("mail delivery is not configured")
	ErrMailDelivery          = errors.New("mail delivery failed")
	ErrInvalidOTP            = errors.New("invalid or expired OTP")
	ErrInvalidTOTP           = errors.New("invalid TOTP code")
	ErrInvalidMFA            = errors.New("invalid or expired MFA session")
	ErrMFADifferentMethod    = errors.New("a different authentication method is required")
	ErrTOTPNotConfigured     = errors.New("TOTP is not configured")
	ErrOTPNotConfigured      = errors.New("OTP is not configured")
	ErrOAuth2NotConfigured   = errors.New("OAuth2 is not configured")
	ErrOAuth2Exchange        = errors.New("failed to exchange OAuth2 code")
	ErrOAuth2UserInfo        = errors.New("failed to fetch OAuth2 user")
	ErrOAuth2State           = errors.New("invalid or expired OAuth2 state")
	ErrOAuth2EmailRequired   = errors.New("OAuth2 provider returned no verified email")
	ErrOAuth2AccountConflict = errors.New("OAuth2 account is not linkable")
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
	st                      store.Store
	blobs                   blobstore.Store
	realtime                *RealtimeBroker
	mail                    mailer.Mailer
	mailTemplates           *mailer.Templates
	appName                 string
	appURL                  string
	appURLConfigured        bool
	appURLDefaultConfigured bool
	authPolicy              AuthPolicy
	authMu                  sync.Mutex
	authRate                map[string][]time.Time
	authCooldown            map[string]time.Time
	settingsMu              sync.Mutex
	settingsDefaults        Settings
	settingsCache           *Settings
	settingsCacheExpires    time.Time
	settingsApplied         *Settings
	totpKey                 []byte
	otpPepper               []byte
	otpGenerator            func(int) string

	oauth2SecretResolver func(string) string
	oauth2RedirectURLs   []string
	oauth2HTTPClient     *http.Client
	hooks                *HookRegistry
	hooksMu              *sync.RWMutex
	authHooks            *AuthHookRegistry
	authHooksMu          *sync.RWMutex
	startupHooks         *StartupHookRegistry
	startupHooksMu       *sync.RWMutex
	startupConfig        map[string]any
	startupOnce          sync.Once
	startupErr           error

	// batch is set on the per-attempt App copy used by ExecuteBatch; record
	// side effects that must wait for the commit are queued on it.
	batch *batchEffects
}

// New creates an App backed by the provided store.
func New(st store.Store) *App {
	return &App{
		st:               st,
		realtime:         newRealtimeBroker(),
		mailTemplates:    mailer.DefaultTemplates(),
		appName:          defaultAppName,
		appURL:           defaultAppURL,
		authRate:         map[string][]time.Time{},
		authCooldown:     map[string]time.Time{},
		settingsDefaults: defaultSettings(),
		oauth2HTTPClient: &http.Client{Timeout: 10 * time.Second},
		hooks:            NewHookRegistry(),
		hooksMu:          &sync.RWMutex{},
		authHooks:        NewAuthHookRegistry(),
		authHooksMu:      &sync.RWMutex{},
		startupHooks:     NewStartupHookRegistry(),
		startupHooksMu:   &sync.RWMutex{},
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
