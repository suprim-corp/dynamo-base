package core

import (
	"net/http"

	"github.com/suprim-corp/dynamo-base/internal/blobstore"
	"github.com/suprim-corp/dynamo-base/internal/mailer"
)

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
