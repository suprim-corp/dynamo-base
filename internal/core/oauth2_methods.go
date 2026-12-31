package core

func (a *App) oauth2AuthMethods(col map[string]any) (map[string]any, []any) {
	cfg := oauth2ConfigFromCollection(col)
	result := map[string]any{
		"enabled":   cfg.Enabled,
		"providers": []any{},
	}
	if !cfg.Enabled {
		return result, []any{}
	}
	providers := make([]any, 0, len(cfg.Providers))
	legacy := make([]any, 0, len(cfg.Providers))
	for _, providerCfg := range cfg.Providers {
		if providerCfg.ClientID == "" || providerCfg.AuthURL == "" || providerCfg.TokenURL == "" || providerCfg.UserInfoURL == "" {
			continue
		}
		if a.oauth2ClientSecret(providerCfg.ClientSecretEnv) == "" {
			continue
		}
		verifier := ""
		challenge := ""
		challengeMethod := ""
		if providerCfg.PKCE {
			verifier = oauth2PKCEVerifier()
			challenge = oauth2PKCEChallenge(verifier)
			challengeMethod = "S256"
		}
		state, err := a.newOAuth2State(col, providerCfg.Name, challenge)
		if err != nil {
			continue
		}
		adapter := newOAuth2ProviderAdapter(providerCfg, a.oauth2HTTPClient)
		authURL := adapter.authURL(state, challenge)
		if authURL == "" {
			continue
		}
		info := map[string]any{
			"name":                providerCfg.Name,
			"displayName":         providerCfg.DisplayName,
			"logo":                "",
			"state":               state,
			"authURL":             authURL,
			"authUrl":             authURL,
			"codeVerifier":        verifier,
			"codeChallenge":       challenge,
			"codeChallengeMethod": challengeMethod,
		}
		providers = append(providers, info)
		legacyInfo := map[string]any{}
		for k, v := range info {
			if k != "logo" {
				legacyInfo[k] = v
			}
		}
		legacy = append(legacy, legacyInfo)
	}
	result["providers"] = providers
	result["enabled"] = cfg.Enabled && len(providers) > 0
	return result, legacy
}
