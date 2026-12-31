package core

import (
	"fmt"

	"github.com/suprim-corp/dynamo-base/internal/filter"
)

const (
	defaultOTPDuration = 180
	defaultOTPLength   = 8
	defaultMFADuration = 600
	minAuthDuration    = 10
	maxAuthDuration    = 86400
	minOTPLength       = 4
	maxOTPLength       = 10
)

func applyAuthExtraDefaults(col map[string]any) {
	applyOAuth2Defaults(col)
	otp, ok := col["otp"].(map[string]any)
	if col["otp"] == nil || !ok {
		if col["otp"] == nil {
			otp = map[string]any{}
			col["otp"] = otp
		}
	}
	if otp != nil {
		if _, exists := otp["enabled"]; !exists {
			otp["enabled"] = false
		}
		if _, exists := otp["duration"]; !exists {
			otp["duration"] = int64(defaultOTPDuration)
		}
		if _, exists := otp["length"]; !exists {
			otp["length"] = int64(defaultOTPLength)
		}
	}

	mfa, ok := col["mfa"].(map[string]any)
	if col["mfa"] == nil || !ok {
		if col["mfa"] == nil {
			mfa = map[string]any{}
			col["mfa"] = mfa
		}
	}
	if mfa != nil {
		if _, exists := mfa["enabled"]; !exists {
			mfa["enabled"] = false
		}
		if _, exists := mfa["duration"]; !exists {
			mfa["duration"] = int64(defaultMFADuration)
		}
		if _, exists := mfa["rule"]; !exists {
			mfa["rule"] = ""
		}
	}
}

func otpConfig(col map[string]any) (enabled bool, duration int, length int) {
	cfg, _ := col["otp"].(map[string]any)
	duration = int(intVal(cfg, "duration", defaultOTPDuration))
	length = int(intVal(cfg, "length", defaultOTPLength))
	enabled = boolVal(cfg, "enabled")
	if duration <= 0 {
		duration = defaultOTPDuration
	}
	if length <= 0 {
		length = defaultOTPLength
	}
	return enabled, duration, length
}

func mfaConfig(col map[string]any) (enabled bool, duration int, rule string) {
	cfg, _ := col["mfa"].(map[string]any)
	duration = int(intVal(cfg, "duration", defaultMFADuration))
	rule = strVal(cfg, "rule")
	enabled = boolVal(cfg, "enabled")
	if duration <= 0 {
		duration = defaultMFADuration
	}
	return enabled, duration, rule
}

func validateAuthExtraOptions(col map[string]any, verr *ValidationError) {
	if !collectionIsAuth(col) {
		return
	}
	validateOAuth2Options(col, verr)
	if raw, exists := col["otp"]; exists && raw != nil {
		if _, ok := raw.(map[string]any); !ok {
			verr.add("otp", "Must be an object.")
		}
	}
	if raw, exists := col["mfa"]; exists && raw != nil {
		if _, ok := raw.(map[string]any); !ok {
			verr.add("mfa", "Must be an object.")
		}
	}

	otpCfg, _ := col["otp"].(map[string]any)
	otpEnabled := boolVal(otpCfg, "enabled")
	if otpEnabled {
		otpDuration := int(intVal(otpCfg, "duration", defaultOTPDuration))
		otpLength := int(intVal(otpCfg, "length", defaultOTPLength))
		if otpDuration < minAuthDuration || otpDuration > maxAuthDuration {
			verr.add("otp.duration", fmt.Sprintf("Must be between %d and %d seconds.", minAuthDuration, maxAuthDuration))
		}
		if otpLength < minOTPLength || otpLength > maxOTPLength {
			verr.add("otp.length", fmt.Sprintf("Must be between %d and %d digits.", minOTPLength, maxOTPLength))
		}
	}

	mfaCfg, _ := col["mfa"].(map[string]any)
	mfaEnabled := boolVal(mfaCfg, "enabled")
	if !mfaEnabled {
		return
	}
	mfaDuration := int(intVal(mfaCfg, "duration", defaultMFADuration))
	mfaRule := strVal(mfaCfg, "rule")
	if mfaDuration < minAuthDuration || mfaDuration > maxAuthDuration {
		verr.add("mfa.duration", fmt.Sprintf("Must be between %d and %d seconds.", minAuthDuration, maxAuthDuration))
	}
	if mfaRule != "" {
		if err := filter.Validate(mfaRule); err != nil {
			verr.add("mfa.rule", err.Error())
		}
	}
	methods := 0
	if passwordAuthEnabled(col) {
		methods++
	}
	if otpEnabled {
		methods++
	}
	if oauth2Enabled(col) {
		methods++
	}
	if methods < 2 {
		verr.add("mfa.enabled", "MFA requires at least 2 auth methods to be enabled.")
	}
}
