package core

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

const (
	defaultAppName = "DynamoBase"
	defaultAppURL  = "http://127.0.0.1:8090"

	authTokenTypeVerification  = "verification"
	authTokenTypePasswordReset = "password_reset"
	authTokenTypeEmailChange   = "email_change"

	defaultAuthTokenTTL          = 72 * time.Hour
	defaultAuthRequestCooldown   = 60 * time.Second
	defaultAuthRequestsPerMinute = 20
	defaultMaxChallengeAttempts  = 5

	actionPathVerification  = "/verify-email"
	actionPathPasswordReset = "/reset-password"
	actionPathEmailChange   = "/confirm-email-change"
)

// AuthPolicy controls token lifetime, resend cooldown, per-IP request limits
// and the clock used by the email auth flows. Zero fields use defaults.
type AuthPolicy struct {
	TokenTTL             time.Duration
	RequestCooldown      time.Duration
	MaxRequestsPerMinute int
	MaxChallengeAttempts int
	Now                  func() time.Time
}

// RateLimitError is returned when an auth request exceeds its per-IP window.
type RateLimitError struct {
	RetryAfter time.Duration
}

func (e *RateLimitError) Error() string { return "too many requests" }

// SetAuthPolicy replaces the auth flow policy. Zero values fall back to the
// built-in defaults.
func (a *App) SetAuthPolicy(policy AuthPolicy) {
	policy = normalizedAuthPolicyValue(policy)
	a.authMu.Lock()
	a.authPolicy = policy
	a.authRate = map[string][]time.Time{}
	a.authCooldown = map[string]time.Time{}
	a.authMu.Unlock()

	a.settingsMu.Lock()
	a.settingsDefaults.Auth = SettingsAuth{
		TokenTTLSeconds:      int64(policy.TokenTTL / time.Second),
		CooldownSeconds:      int64(policy.RequestCooldown / time.Second),
		RateLimitPerMinute:   policy.MaxRequestsPerMinute,
		MaxChallengeAttempts: policy.MaxChallengeAttempts,
	}
	a.settingsCache = nil
	a.settingsApplied = nil
	a.settingsMu.Unlock()
}

func normalizedAuthPolicyValue(p AuthPolicy) AuthPolicy {
	if p.TokenTTL <= 0 {
		p.TokenTTL = defaultAuthTokenTTL
	}
	if p.RequestCooldown < 0 {
		p.RequestCooldown = 0
	} else if p.RequestCooldown == 0 {
		p.RequestCooldown = defaultAuthRequestCooldown
	}
	if p.MaxRequestsPerMinute <= 0 {
		p.MaxRequestsPerMinute = defaultAuthRequestsPerMinute
	}
	if p.MaxChallengeAttempts <= 0 {
		p.MaxChallengeAttempts = defaultMaxChallengeAttempts
	}
	return p
}

func (a *App) normalizedAuthPolicy() AuthPolicy {
	a.authMu.Lock()
	p := a.authPolicy
	a.authMu.Unlock()
	return normalizedAuthPolicyValue(p)
}

func (a *App) maxChallengeAttempts() int {
	return a.normalizedAuthPolicy().MaxChallengeAttempts
}

func (a *App) authNow() time.Time {
	a.authMu.Lock()
	now := a.authPolicy.Now
	a.authMu.Unlock()
	if now != nil {
		return now().UTC()
	}
	return time.Now().UTC()
}

func (a *App) checkAuthRate(scope, clientIP string) error {
	policy := a.normalizedAuthPolicy()
	now := a.authNow()
	if clientIP == "" {
		clientIP = "unknown"
	}
	key := scope + "\x00" + clientIP
	a.authMu.Lock()
	defer a.authMu.Unlock()
	if a.authRate == nil {
		a.authRate = map[string][]time.Time{}
	}
	cutoff := now.Add(-time.Minute)
	if len(a.authRate) > 1024 {
		for k, ts := range a.authRate {
			if len(ts) == 0 || !ts[len(ts)-1].After(cutoff) {
				delete(a.authRate, k)
			}
		}
	}
	times := a.authRate[key]
	keep := make([]time.Time, 0, len(times)+1)
	for _, t := range times {
		if t.After(cutoff) {
			keep = append(keep, t)
		}
	}
	if len(keep) >= policy.MaxRequestsPerMinute {
		retry := time.Minute - now.Sub(keep[0])
		if retry < time.Second {
			retry = time.Second
		}
		a.authRate[key] = keep
		return &RateLimitError{RetryAfter: retry}
	}
	a.authRate[key] = append(keep, now)
	return nil
}

func (a *App) authCooldownActive(key string, now time.Time) bool {
	policy := a.normalizedAuthPolicy()
	if policy.RequestCooldown <= 0 {
		return false
	}
	a.authMu.Lock()
	defer a.authMu.Unlock()
	last, ok := a.authCooldown[key]
	return ok && now.Sub(last) < policy.RequestCooldown
}

func (a *App) reserveAuthCooldown(ctx context.Context, cid, typ, key, rid string, now time.Time) (bool, error) {
	policy := a.normalizedAuthPolicy()
	if a.authCooldownActive(key, now) {
		return false, nil
	}
	if rid != "" {
		tok, err := a.st.GetAuthToken(ctx, cid, rid, typ)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return false, err
		}
		if err == nil {
			lastSec := intVal(tok, "lastSentAt", 0)
			if lastSec > 0 && policy.RequestCooldown > 0 &&
				now.Sub(time.Unix(lastSec, 0).UTC()) < policy.RequestCooldown {
				a.authMu.Lock()
				if a.authCooldown == nil {
					a.authCooldown = map[string]time.Time{}
				}
				if existing, ok := a.authCooldown[key]; !ok || time.Unix(lastSec, 0).UTC().After(existing) {
					a.authCooldown[key] = time.Unix(lastSec, 0).UTC()
				}
				a.authMu.Unlock()
				return false, nil
			}
		}
	}
	a.authMu.Lock()
	defer a.authMu.Unlock()
	if a.authCooldown == nil {
		a.authCooldown = map[string]time.Time{}
	}
	if last, ok := a.authCooldown[key]; ok && policy.RequestCooldown > 0 && now.Sub(last) < policy.RequestCooldown {
		return false, nil
	}
	if len(a.authCooldown) > 1024 {
		for k, last := range a.authCooldown {
			if policy.RequestCooldown <= 0 || now.Sub(last) >= policy.RequestCooldown {
				delete(a.authCooldown, k)
			}
		}
	}
	a.authCooldown[key] = now
	return true, nil
}

func (a *App) clearAuthCooldown(key string) {
	a.authMu.Lock()
	defer a.authMu.Unlock()
	delete(a.authCooldown, key)
}

func cooldownKey(cid, typ, scope string) string {
	return cid + "\x00" + typ + "\x00" + scope
}

func (a *App) findAuthRecordByEmail(ctx context.Context, col map[string]any, email string) (map[string]any, error) {
	records, err := a.st.ListRecordsConsistent(ctx, collectionID(col))
	if err != nil {
		return nil, err
	}
	for _, rec := range records {
		if strings.EqualFold(strings.TrimSpace(strVal(rec, "email")), strings.TrimSpace(email)) {
			return rec, nil
		}
	}
	return nil, nil
}
