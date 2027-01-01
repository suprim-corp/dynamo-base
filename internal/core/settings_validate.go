package core

import (
	"fmt"
	"strings"
)

func applySettingsPatch(s *Settings, patch map[string]any) ([]string, error) {
	return applySettingsPatchWithOptions(s, patch, true)
}

func applySettingsPatchWithOptions(s *Settings, patch map[string]any, checkCross bool) ([]string, error) {
	verr := newValidationError()
	changed := make([]string, 0)
	if patch == nil {
		return changed, nil
	}
	keys := sortedMapKeys(patch)
	for _, groupKey := range keys {
		value := patch[groupKey]
		if !isMutableSettingsGroup(groupKey) {
			switch {
			case groupKey == "services":
				verr.add(groupKey, "Read-only setting.")
			case isSecretSettingKey(groupKey):
				verr.add(groupKey, "Secrets cannot be configured through the API; use environment variables.")
			default:
				verr.add(groupKey, "Unknown setting.")
			}
			continue
		}
		group, ok := asMap(value)
		if !ok {
			verr.add(groupKey, "Must be an object.")
			continue
		}
		for _, fieldKey := range sortedMapKeys(group) {
			path := groupKey + "." + fieldKey
			if isSecretSettingKey(fieldKey) {
				verr.add(path, "Secrets cannot be configured through the API; use environment variables.")
				continue
			}
			applied := applySettingField(s, groupKey, fieldKey, group[fieldKey], path, verr)
			if !applied && !hasFieldError(verr, path) {
				verr.add(path, "Unknown setting.")
			}
			if applied {
				changed = append(changed, path)
			}
		}
	}
	if !verr.empty() {
		return nil, verr
	}
	if checkCross && containsString(s.CORS.AllowedOrigins, "*") && s.CORS.AllowCredentials {
		verr.add("cors.allowCredentials", "Wildcard origin cannot be combined with credentials.")
		return nil, verr
	}
	return changed, nil
}

func applySettingField(s *Settings, group, key string, value any, path string, verr *ValidationError) bool {
	switch group {
	case "meta":
		return applyMetaSetting(s, key, value, path, verr)
	case "cors":
		return applyCORSSetting(s, key, value, path, verr)
	case "limits":
		return applyLimitSetting(s, key, value, path, verr)
	case "logs":
		return applyLogSetting(s, key, value, path, verr)
	case "auth":
		return applyAuthSetting(s, key, value, path, verr)
	case "batch":
		return applyBatchSetting(s, key, value, path, verr)
	}
	return false
}

func isMutableSettingsGroup(key string) bool {
	switch key {
	case "meta", "cors", "limits", "logs", "auth", "batch":
		return true
	}
	return false
}

func isSecretSettingKey(key string) bool {
	lower := strings.ToLower(key)
	for _, token := range []string{
		"secret", "password", "credential", "apikey", "api_key",
		"accesskey", "access_key", "privatekey", "private_key",
	} {
		if strings.Contains(lower, token) {
			return true
		}
	}
	return false
}

func hasFieldError(verr *ValidationError, field string) bool {
	_, exists := verr.Fields[field]
	return exists
}

func applyMetaSetting(s *Settings, key string, value any, path string, verr *ValidationError) bool {
	switch key {
	case "appName":
		name, ok := value.(string)
		name = strings.TrimSpace(name)
		if !ok || name == "" || len(name) > 128 {
			verr.add(path, "Must be a non-empty string up to 128 characters.")
			return false
		}
		s.Meta.AppName = name
		return true
	case "appURL":
		raw, ok := value.(string)
		if !ok {
			verr.add(path, "Must be a string.")
			return false
		}
		normalized, err := normalizeSettingAppURL(raw)
		if err != nil {
			verr.add(path, err.Error())
			return false
		}
		s.Meta.AppURL = normalized
		return true
	}
	return false
}

func applyCORSSetting(s *Settings, key string, value any, path string, verr *ValidationError) bool {
	switch key {
	case "allowedOrigins":
		raw, ok := toSettingsSlice(value)
		if !ok || len(raw) > 100 {
			verr.add(path, "Must be an array of at most 100 origins.")
			return false
		}
		origins := make([]string, 0, len(raw))
		seen := map[string]bool{}
		valid := true
		for i, item := range raw {
			str, ok := item.(string)
			if !ok {
				valid = false
				verr.add(fmt.Sprintf("%s.%d", path, i), "Must be a string.")
				continue
			}
			if str == "*" {
				if !seen[str] {
					seen[str] = true
					origins = append(origins, str)
				}
				continue
			}
			normalized, err := normalizeSettingOrigin(str)
			if err != nil {
				valid = false
				verr.add(fmt.Sprintf("%s.%d", path, i), err.Error())
				continue
			}
			if !seen[normalized] {
				seen[normalized] = true
				origins = append(origins, normalized)
			}
		}
		if !valid {
			return false
		}
		s.CORS.AllowedOrigins = origins
		return true
	case "allowCredentials":
		v, ok := value.(bool)
		if !ok {
			verr.add(path, "Must be a boolean.")
			return false
		}
		s.CORS.AllowCredentials = v
		return true
	}
	return false
}
