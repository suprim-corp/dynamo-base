package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/api"
	"github.com/suprim-corp/dynamo-base/internal/core"
)

func loadAPIConfig() (api.Config, error) {
	origins := make([]string, 0)
	if raw := strings.TrimSpace(os.Getenv("DYNAMO_BASE_CORS_ORIGINS")); raw != "" {
		for _, origin := range strings.Split(raw, ",") {
			origin = strings.TrimSpace(origin)
			if origin != "" {
				origins = append(origins, origin)
			}
		}
	}
	trustedProxies := make([]string, 0)
	if raw := strings.TrimSpace(os.Getenv("DYNAMO_BASE_TRUSTED_PROXIES")); raw != "" {
		for _, proxy := range strings.Split(raw, ",") {
			proxy = strings.TrimSpace(proxy)
			if proxy != "" {
				trustedProxies = append(trustedProxies, proxy)
			}
		}
	}

	allowCredentials := false
	if raw := strings.TrimSpace(os.Getenv("DYNAMO_BASE_CORS_ALLOW_CREDENTIALS")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return api.Config{}, fmt.Errorf("invalid DYNAMO_BASE_CORS_ALLOW_CREDENTIALS %q: %w", raw, err)
		}
		allowCredentials = parsed
	}

	maxBodyBytes := api.DefaultMaxBodyBytes
	if raw := strings.TrimSpace(os.Getenv("DYNAMO_BASE_MAX_BODY_BYTES")); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed <= 0 {
			return api.Config{}, fmt.Errorf("invalid DYNAMO_BASE_MAX_BODY_BYTES %q: must be a positive integer", raw)
		}
		maxBodyBytes = parsed
	}

	maxUploadBodyBytes := api.DefaultMaxUploadBodyBytes
	if raw := strings.TrimSpace(os.Getenv("DYNAMO_BASE_MAX_UPLOAD_BYTES")); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed <= 0 {
			return api.Config{}, fmt.Errorf("invalid DYNAMO_BASE_MAX_UPLOAD_BYTES %q: must be a positive integer", raw)
		}
		maxUploadBodyBytes = parsed
	}

	return api.NormalizeConfig(api.Config{
		AllowedOrigins:     origins,
		AllowCredentials:   allowCredentials,
		MaxBodyBytes:       maxBodyBytes,
		MaxUploadBodyBytes: maxUploadBodyBytes,
		TrustedProxies:     trustedProxies,
	})
}

func loadAuthPolicy() (core.AuthPolicy, error) {
	var policy core.AuthPolicy
	if raw := strings.TrimSpace(os.Getenv("DYNAMO_BASE_AUTH_TOKEN_TTL_SECONDS")); raw != "" {
		seconds, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || seconds <= 0 {
			return core.AuthPolicy{}, fmt.Errorf("invalid DYNAMO_BASE_AUTH_TOKEN_TTL_SECONDS %q: must be a positive integer", raw)
		}
		policy.TokenTTL = time.Duration(seconds) * time.Second
	}
	if raw := strings.TrimSpace(os.Getenv("DYNAMO_BASE_AUTH_COOLDOWN_SECONDS")); raw != "" {
		seconds, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || seconds <= 0 {
			return core.AuthPolicy{}, fmt.Errorf("invalid DYNAMO_BASE_AUTH_COOLDOWN_SECONDS %q: must be a positive integer", raw)
		}
		policy.RequestCooldown = time.Duration(seconds) * time.Second
	}
	if raw := strings.TrimSpace(os.Getenv("DYNAMO_BASE_AUTH_RATE_LIMIT_PER_MINUTE")); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit <= 0 {
			return core.AuthPolicy{}, fmt.Errorf("invalid DYNAMO_BASE_AUTH_RATE_LIMIT_PER_MINUTE %q: must be a positive integer", raw)
		}
		policy.MaxRequestsPerMinute = limit
	}
	if raw := strings.TrimSpace(os.Getenv("DYNAMO_BASE_AUTH_MAX_CHALLENGE_ATTEMPTS")); raw != "" {
		attempts, err := strconv.Atoi(raw)
		if err != nil || attempts <= 0 {
			return core.AuthPolicy{}, fmt.Errorf("invalid DYNAMO_BASE_AUTH_MAX_CHALLENGE_ATTEMPTS %q: must be a positive integer", raw)
		}
		policy.MaxChallengeAttempts = attempts
	}
	return policy, nil
}

func loadLogDefaults() (bool, int, error) {
	enabled := true
	if raw := strings.TrimSpace(os.Getenv("DYNAMO_BASE_LOGS_ENABLED")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return false, 0, fmt.Errorf("invalid DYNAMO_BASE_LOGS_ENABLED %q: %w", raw, err)
		}
		enabled = parsed
	}
	retention := 30
	if raw := strings.TrimSpace(os.Getenv("DYNAMO_BASE_LOG_RETENTION_DAYS")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 365 {
			return false, 0, fmt.Errorf("invalid DYNAMO_BASE_LOG_RETENTION_DAYS %q: must be between 1 and 365", raw)
		}
		retention = parsed
	}
	return enabled, retention, nil
}

func loadHooksConfig() (string, time.Duration, error) {
	dir := strings.TrimSpace(os.Getenv("DYNAMO_BASE_HOOKS_DIR"))
	timeout := 1000
	if raw := strings.TrimSpace(os.Getenv("DYNAMO_BASE_HOOK_TIMEOUT_MS")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 5000 {
			return "", 0, fmt.Errorf("invalid DYNAMO_BASE_HOOK_TIMEOUT_MS %q: must be between 1 and 5000", raw)
		}
		timeout = parsed
	}
	return dir, time.Duration(timeout) * time.Millisecond, nil
}
func loadTOTPKey() ([]byte, error) {
	raw := strings.TrimSpace(os.Getenv("DYNAMO_BASE_TOTP_KEY"))
	if raw == "" {
		return nil, nil
	}
	key, err := core.ParseTOTPKey(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid DYNAMO_BASE_TOTP_KEY: %w", err)
	}
	return key, nil
}

func loadAuthPepper() ([]byte, error) {
	raw := strings.TrimSpace(os.Getenv("DYNAMO_BASE_AUTH_PEPPER"))
	if raw == "" {
		return nil, nil
	}
	key, err := core.ParseTOTPKey(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid DYNAMO_BASE_AUTH_PEPPER: %w", err)
	}
	return key, nil
}
