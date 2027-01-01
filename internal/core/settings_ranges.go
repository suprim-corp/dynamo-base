package core

import "fmt"

func applyLimitSetting(s *Settings, key string, value any, path string, verr *ValidationError) bool {
	var target *int64
	var max int64
	switch key {
	case "maxBodyBytes":
		target, max = &s.Limits.MaxBodyBytes, maxBodyBytesLimit
	case "maxUploadBodyBytes":
		target, max = &s.Limits.MaxUploadBodyBytes, maxUploadBytesLimit
	default:
		return false
	}
	v, ok := settingInt64(value)
	if !ok || v < 1 || v > max {
		verr.add(path, fmt.Sprintf("Must be an integer between 1 and %d.", max))
		return false
	}
	*target = v
	return true
}

func applyLogSetting(s *Settings, key string, value any, path string, verr *ValidationError) bool {
	switch key {
	case "enabled":
		v, ok := value.(bool)
		if !ok {
			verr.add(path, "Must be a boolean.")
			return false
		}
		s.Logs.Enabled = v
		return true
	case "retentionDays":
		v, ok := settingInt64(value)
		if !ok || v < 1 || v > maxLogRetentionDays {
			verr.add(path, fmt.Sprintf("Must be an integer between 1 and %d.", maxLogRetentionDays))
			return false
		}
		s.Logs.RetentionDays = int(v)
		return true
	}
	return false
}

func applyBatchSetting(s *Settings, key string, value any, path string, verr *ValidationError) bool {
	if key == "enabled" {
		v, ok := value.(bool)
		if !ok {
			verr.add(path, "Must be a boolean.")
			return false
		}
		s.Batch.Enabled = v
		return true
	}
	var min, max int64
	switch key {
	case "maxRequests":
		min, max = 1, maxBatchRequests
	case "timeout":
		min, max = 1, maxBatchTimeout
	case "maxBodySize":
		min, max = 1, maxUploadBytesLimit
	default:
		return false
	}
	v, ok := settingInt64(value)
	if !ok || v < min || v > max {
		verr.add(path, fmt.Sprintf("Must be an integer between %d and %d.", min, max))
		return false
	}
	switch key {
	case "maxRequests":
		s.Batch.MaxRequests = int(v)
	case "timeout":
		s.Batch.Timeout = v
	default:
		s.Batch.MaxBodySize = v
	}
	return true
}

func applyAuthSetting(s *Settings, key string, value any, path string, verr *ValidationError) bool {
	switch key {
	case "tokenTTLSeconds":
		v, ok := settingInt64(value)
		if !ok || v < 1 || v > 10*365*24*60*60 {
			verr.add(path, "Must be a positive integer number of seconds.")
			return false
		}
		s.Auth.TokenTTLSeconds = v
		return true
	case "cooldownSeconds":
		v, ok := settingInt64(value)
		if !ok || v < 1 || v > 7*24*60*60 {
			verr.add(path, "Must be an integer number of seconds between 1 and 604800.")
			return false
		}
		s.Auth.CooldownSeconds = v
		return true
	case "rateLimitPerMinute":
		v, ok := settingInt64(value)
		if !ok || v < 1 || v > 100000 {
			verr.add(path, "Must be an integer between 1 and 100000.")
			return false
		}
		s.Auth.RateLimitPerMinute = int(v)
		return true
	case "maxChallengeAttempts":
		v, ok := settingInt64(value)
		if !ok || v < 1 || v > 100 {
			verr.add(path, "Must be an integer between 1 and 100.")
			return false
		}
		s.Auth.MaxChallengeAttempts = int(v)
		return true
	}
	return false
}
