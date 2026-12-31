package core

// CollectionAuthMethods returns the PocketBase-compatible auth-methods
// response for an auth collection, including OTP, MFA and TOTP availability.
func (a *App) CollectionAuthMethods(col map[string]any) (map[string]any, error) {
	if !collectionIsAuth(col) {
		return nil, ErrNotFound
	}
	passwordEnabled := passwordAuthEnabled(col)
	identityFields := passwordIdentityFields(col)
	if !passwordEnabled {
		identityFields = []string{}
	}
	otpEnabled, otpDuration, _ := otpConfig(col)
	mfaEnabled, mfaDuration, _ := mfaConfig(col)
	if !otpEnabled {
		otpDuration = 0
	}
	if !mfaEnabled {
		mfaDuration = 0
	}
	usernamePassword := passwordEnabled && containsString(identityFields, "username")
	emailPassword := passwordEnabled && containsString(identityFields, "email")
	oauth2Methods, legacyProviders := a.oauth2AuthMethods(col)
	return map[string]any{
		"password": map[string]any{
			"enabled":        passwordEnabled,
			"identityFields": identityFields,
		},
		"oauth2": oauth2Methods,
		"otp": map[string]any{
			"enabled":  otpEnabled,
			"duration": otpDuration,
		},
		"mfa": map[string]any{
			"enabled":  mfaEnabled,
			"duration": mfaDuration,
		},
		"totp": map[string]any{
			"enabled": a.TOTPConfigured(),
		},
		"authProviders":    legacyProviders,
		"usernamePassword": usernamePassword,
		"emailPassword":    emailPassword,
	}, nil
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
