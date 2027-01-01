package core

import (
	"context"
	"errors"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

const (
	settingsCacheTTL        = 5 * time.Second
	defaultLogRetentionDays = 30
	maxLogRetentionDays     = 365
	defaultMaxBodyBytes     = 4 << 20
	defaultMaxUploadBytes   = 64 << 20
	maxBodyBytesLimit       = 1 << 30
	maxUploadBytesLimit     = 5 << 30
	defaultBatchMaxRequests = 50
	// maxBatchRequests fits the DynamoDB limit of 100 write actions per
	// transaction: each touched collection adds one index-state guard and
	// every request needs at least one more action, so 99 plain requests on
	// one collection is the largest batch that can always fit.
	maxBatchRequests    = 99
	defaultBatchTimeout = 3
	maxBatchTimeout     = 600
	// DefaultBatchMaxBodySize is PocketBase's default batch body limit.
	DefaultBatchMaxBodySize = 128 << 20
)

// Settings is the non-secret runtime configuration returned and patched by
// the superuser settings API.
type Settings struct {
	Meta     SettingsMeta     `json:"meta"`
	CORS     SettingsCORS     `json:"cors"`
	Limits   SettingsLimits   `json:"limits"`
	Logs     SettingsLogs     `json:"logs"`
	Auth     SettingsAuth     `json:"auth"`
	Batch    SettingsBatch    `json:"batch"`
	Services SettingsServices `json:"services"`
}

// SettingsBatch configures the /api/batch endpoint.
type SettingsBatch struct {
	Enabled     bool  `json:"enabled"`
	MaxRequests int   `json:"maxRequests"`
	Timeout     int64 `json:"timeout"`
	MaxBodySize int64 `json:"maxBodySize"`
}

type SettingsMeta struct {
	AppName string `json:"appName"`
	AppURL  string `json:"appURL"`
}

type SettingsCORS struct {
	AllowedOrigins   []string `json:"allowedOrigins"`
	AllowCredentials bool     `json:"allowCredentials"`
}

type SettingsLimits struct {
	MaxBodyBytes       int64 `json:"maxBodyBytes"`
	MaxUploadBodyBytes int64 `json:"maxUploadBodyBytes"`
}

type SettingsLogs struct {
	Enabled       bool `json:"enabled"`
	RetentionDays int  `json:"retentionDays"`
}

type SettingsAuth struct {
	TokenTTLSeconds      int64 `json:"tokenTTLSeconds"`
	CooldownSeconds      int64 `json:"cooldownSeconds"`
	RateLimitPerMinute   int   `json:"rateLimitPerMinute"`
	MaxChallengeAttempts int   `json:"maxChallengeAttempts"`
}

// SettingsServices reports integration configuration without exposing values.
type SettingsServices struct {
	MailConfigured        bool `json:"mailConfigured"`
	FileStorageConfigured bool `json:"fileStorageConfigured"`
	OTPConfigured         bool `json:"otpConfigured"`
	TOTPConfigured        bool `json:"totpConfigured"`
}

func defaultSettings() Settings {
	return Settings{
		Meta: SettingsMeta{AppName: defaultAppName, AppURL: defaultAppURL},
		CORS: SettingsCORS{AllowedOrigins: []string{}},
		Limits: SettingsLimits{
			MaxBodyBytes:       defaultMaxBodyBytes,
			MaxUploadBodyBytes: defaultMaxUploadBytes,
		},
		Logs: SettingsLogs{Enabled: true, RetentionDays: defaultLogRetentionDays},
		Auth: SettingsAuth{
			TokenTTLSeconds:      int64(defaultAuthTokenTTL / time.Second),
			CooldownSeconds:      int64(defaultAuthRequestCooldown / time.Second),
			RateLimitPerMinute:   defaultAuthRequestsPerMinute,
			MaxChallengeAttempts: defaultMaxChallengeAttempts,
		},
		Batch: SettingsBatch{
			MaxRequests: defaultBatchMaxRequests,
			Timeout:     defaultBatchTimeout,
			MaxBodySize: DefaultBatchMaxBodySize,
		},
	}
}

func cloneSettings(s Settings) Settings {
	out := s
	out.CORS.AllowedOrigins = append([]string(nil), s.CORS.AllowedOrigins...)
	if out.CORS.AllowedOrigins == nil {
		out.CORS.AllowedOrigins = []string{}
	}
	out.Services = SettingsServices{}
	return out
}

func settingsRuntimeEqual(a, b Settings) bool {
	if a.Meta != b.Meta || a.CORS.AllowCredentials != b.CORS.AllowCredentials ||
		a.Limits != b.Limits || a.Logs != b.Logs || a.Auth != b.Auth || a.Batch != b.Batch {
		return false
	}
	return stringSlicesEqual(a.CORS.AllowedOrigins, b.CORS.AllowedOrigins)
}

// SetHTTPDefaults seeds the settings defaults from the API environment.
func (a *App) SetHTTPDefaults(origins []string, allowCredentials bool, maxBodyBytes, maxUploadBodyBytes int64) {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	a.settingsDefaults.CORS.AllowedOrigins = append([]string{}, origins...)
	a.settingsDefaults.CORS.AllowCredentials = allowCredentials
	if maxBodyBytes > 0 {
		a.settingsDefaults.Limits.MaxBodyBytes = maxBodyBytes
	}
	if maxUploadBodyBytes > 0 {
		a.settingsDefaults.Limits.MaxUploadBodyBytes = maxUploadBodyBytes
	}
	a.settingsCache = nil
	a.settingsApplied = nil
}

// SetLogDefaults seeds log retention defaults from the environment.
func (a *App) SetLogDefaults(enabled bool, retentionDays int) {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	a.settingsDefaults.Logs.Enabled = enabled
	if retentionDays > 0 {
		a.settingsDefaults.Logs.RetentionDays = retentionDays
	}
	a.settingsCache = nil
	a.settingsApplied = nil
}

func (a *App) invalidateSettingsCache() {
	a.settingsMu.Lock()
	a.settingsCache = nil
	a.settingsApplied = nil
	a.settingsMu.Unlock()
}

// GetSettings returns effective environment defaults plus persisted overrides.
func (a *App) GetSettings(ctx context.Context) (Settings, error) {
	if a.st == nil {
		a.settingsMu.Lock()
		out := cloneSettings(a.settingsDefaults)
		a.settingsMu.Unlock()
		return a.withSettingsServices(out), nil
	}
	now := time.Now()
	a.settingsMu.Lock()
	if a.settingsCache != nil && now.Before(a.settingsCacheExpires) {
		out := cloneSettings(*a.settingsCache)
		a.settingsMu.Unlock()
		return a.withSettingsServices(out), nil
	}
	defaults := cloneSettings(a.settingsDefaults)
	a.settingsMu.Unlock()

	overrides, err := a.st.GetSettings(ctx)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return Settings{}, err
	}
	effective := applyStoredOverrides(defaults, overrides)
	a.settingsMu.Lock()
	cached := cloneSettings(effective)
	a.settingsCache = &cached
	a.settingsCacheExpires = time.Now().Add(settingsCacheTTL)
	shouldApply := a.settingsApplied == nil || !settingsRuntimeEqual(*a.settingsApplied, effective)
	if shouldApply {
		applied := cloneSettings(effective)
		a.settingsApplied = &applied
	}
	a.settingsMu.Unlock()
	if shouldApply {
		a.applyRuntimeSettings(effective)
	}
	return a.withSettingsServices(effective), nil
}

func (a *App) withSettingsServices(s Settings) Settings {
	s.Services = SettingsServices{
		MailConfigured:        a.mail != nil,
		FileStorageConfigured: a.blobs != nil,
		OTPConfigured:         a.OTPConfigured(),
		TOTPConfigured:        a.TOTPConfigured(),
	}
	return s
}

func (a *App) applyRuntimeSettings(s Settings) {
	a.settingsMu.Lock()
	a.appName = s.Meta.AppName
	a.appURL = s.Meta.AppURL
	a.appURLConfigured = a.appURLDefaultConfigured || s.Meta.AppURL != defaultAppURL
	a.settingsMu.Unlock()
	a.applyAuthSettings(s.Auth)
}

func (a *App) applyAuthSettings(settings SettingsAuth) {
	ttl := time.Duration(settings.TokenTTLSeconds) * time.Second
	cooldown := time.Duration(settings.CooldownSeconds) * time.Second
	a.authMu.Lock()
	changed := a.authPolicy.TokenTTL != ttl ||
		a.authPolicy.RequestCooldown != cooldown ||
		a.authPolicy.MaxRequestsPerMinute != settings.RateLimitPerMinute ||
		a.authPolicy.MaxChallengeAttempts != settings.MaxChallengeAttempts
	if changed {
		a.authPolicy.TokenTTL = ttl
		a.authPolicy.RequestCooldown = cooldown
		a.authPolicy.MaxRequestsPerMinute = settings.RateLimitPerMinute
		a.authPolicy.MaxChallengeAttempts = settings.MaxChallengeAttempts
		a.authRate = map[string][]time.Time{}
		a.authCooldown = map[string]time.Time{}
	}
	a.authMu.Unlock()
}
