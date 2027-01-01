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
	}
}

// SetOAuth2SecretResolver sets the lookup used to resolve provider
// clientSecretEnv names. Missing names resolve to an empty string.
func (a *App) SetOAuth2SecretResolver(fn func(string) string) {
	a.oauth2SecretResolver = fn
}

// SetOAuth2RedirectURLs configures the exact allowed OAuth2 redirect URLs.
// When empty, the request origin or configured app URL is allowed.
func (a *App) SetOAuth2RedirectURLs(urls []string) {
	a.oauth2RedirectURLs = append([]string(nil), urls...)
}

// OAuth2RedirectURLs returns the configured redirect URL allowlist.
func (a *App) OAuth2RedirectURLs() []string {
	return append([]string(nil), a.oauth2RedirectURLs...)
}

// SetOAuth2HTTPClient overrides the HTTP client used for provider exchange.
func (a *App) SetOAuth2HTTPClient(client *http.Client) {
	if client != nil {
		a.oauth2HTTPClient = client
	}
}

// AppURL returns the configured public application base URL.
func (a *App) AppURL() string {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	return a.appURL
}

// AppURLConfigured reports whether SetAppInfo received a non-empty app URL.
func (a *App) AppURLConfigured() bool {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	return a.appURLConfigured
}

func (a *App) runtimeAppInfo() (string, string) {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	return a.appName, a.appURL
}

// CheckAuthRate applies the configured per-IP auth request rate limit.
func (a *App) CheckAuthRate(scope, clientIP string) error {
	return a.checkAuthRate(scope, clientIP)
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
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	if name != "" {
		a.appName = name
		a.settingsDefaults.Meta.AppName = name
	}
	if appURL != "" {
		a.appURL = appURL
		a.appURLConfigured = true
		a.appURLDefaultConfigured = true
		a.settingsDefaults.Meta.AppURL = appURL
	}
	a.settingsCache = nil
	a.settingsApplied = nil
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
