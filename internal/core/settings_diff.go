package core

import (
	"encoding/json"
	"net/url"
	"sort"
	"strings"
)

func settingsOverrides(defaults, effective Settings) map[string]any {
	out := map[string]any{}
	meta := map[string]any{}
	if effective.Meta.AppName != defaults.Meta.AppName {
		meta["appName"] = effective.Meta.AppName
	}
	if effective.Meta.AppURL != defaults.Meta.AppURL {
		meta["appURL"] = effective.Meta.AppURL
	}
	if len(meta) > 0 {
		out["meta"] = meta
	}
	cors := map[string]any{}
	if !stringSlicesEqual(effective.CORS.AllowedOrigins, defaults.CORS.AllowedOrigins) {
		cors["allowedOrigins"] = append([]string(nil), effective.CORS.AllowedOrigins...)
	}
	if effective.CORS.AllowCredentials != defaults.CORS.AllowCredentials {
		cors["allowCredentials"] = effective.CORS.AllowCredentials
	}
	if len(cors) > 0 {
		out["cors"] = cors
	}
	limits := map[string]any{}
	if effective.Limits.MaxBodyBytes != defaults.Limits.MaxBodyBytes {
		limits["maxBodyBytes"] = effective.Limits.MaxBodyBytes
	}
	if effective.Limits.MaxUploadBodyBytes != defaults.Limits.MaxUploadBodyBytes {
		limits["maxUploadBodyBytes"] = effective.Limits.MaxUploadBodyBytes
	}
	if len(limits) > 0 {
		out["limits"] = limits
	}
	logs := map[string]any{}
	if effective.Logs.Enabled != defaults.Logs.Enabled {
		logs["enabled"] = effective.Logs.Enabled
	}
	if effective.Logs.RetentionDays != defaults.Logs.RetentionDays {
		logs["retentionDays"] = effective.Logs.RetentionDays
	}
	if len(logs) > 0 {
		out["logs"] = logs
	}
	auth := map[string]any{}
	if effective.Auth.TokenTTLSeconds != defaults.Auth.TokenTTLSeconds {
		auth["tokenTTLSeconds"] = effective.Auth.TokenTTLSeconds
	}
	if effective.Auth.CooldownSeconds != defaults.Auth.CooldownSeconds {
		auth["cooldownSeconds"] = effective.Auth.CooldownSeconds
	}
	if effective.Auth.RateLimitPerMinute != defaults.Auth.RateLimitPerMinute {
		auth["rateLimitPerMinute"] = effective.Auth.RateLimitPerMinute
	}
	if effective.Auth.MaxChallengeAttempts != defaults.Auth.MaxChallengeAttempts {
		auth["maxChallengeAttempts"] = effective.Auth.MaxChallengeAttempts
	}
	if len(auth) > 0 {
		out["auth"] = auth
	}
	batch := map[string]any{}
	if effective.Batch.Enabled != defaults.Batch.Enabled {
		batch["enabled"] = effective.Batch.Enabled
	}
	if effective.Batch.MaxRequests != defaults.Batch.MaxRequests {
		batch["maxRequests"] = effective.Batch.MaxRequests
	}
	if effective.Batch.Timeout != defaults.Batch.Timeout {
		batch["timeout"] = effective.Batch.Timeout
	}
	if effective.Batch.MaxBodySize != defaults.Batch.MaxBodySize {
		batch["maxBodySize"] = effective.Batch.MaxBodySize
	}
	if len(batch) > 0 {
		out["batch"] = batch
	}
	return out
}

func sortedMapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func asMap(v any) (map[string]any, bool) {
	if m, ok := v.(map[string]any); ok && m != nil {
		return m, true
	}
	return nil, false
}

func settingInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case json.Number:
		i, err := x.Int64()
		return i, err == nil
	case int:
		return int64(x), true
	case int64:
		return x, true
	case float64:
		if x != float64(int64(x)) {
			return 0, false
		}
		return int64(x), true
	}
	return 0, false
}

func normalizeSettingAppURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errString("must be an absolute http(s) URL without query or fragment")
	}
	return strings.TrimRight(raw, "/"), nil
}

func normalizeSettingOrigin(raw string) (string, error) {
	raw = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "/"))
	u, err := url.Parse(raw)
	if err != nil {
		return "", errString("must be a valid origin")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", errString("scheme must be http or https")
	}
	if u.Host == "" || strings.HasSuffix(u.Host, ":") || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", errString("must be scheme://host[:port]")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", errString("must include a host")
	}
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port != "" {
		host += ":" + port
	}
	return scheme + "://" + host, nil
}

type errString string

func (e errString) Error() string { return string(e) }

func toSettingsSlice(v any) ([]any, bool) {
	switch x := v.(type) {
	case []any:
		return x, true
	case []string:
		out := make([]any, len(x))
		for i := range x {
			out[i] = x[i]
		}
		return out, true
	}
	return nil, false
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
