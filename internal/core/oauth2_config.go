package core

import (
	"regexp"
	"strings"
)

var (
	oauth2EnvPattern        = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	oauth2ProviderNameRegex = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)
)

type oauth2ProviderConfig struct {
	Name            string
	DisplayName     string
	ClientID        string
	ClientSecretEnv string
	AuthURL         string
	TokenURL        string
	UserInfoURL     string
	Scopes          []string
	PKCE            bool
}

type oauth2MappedFields struct {
	ID        string
	Name      string
	Username  string
	AvatarURL string
}

type oauth2Config struct {
	Enabled      bool
	Providers    []oauth2ProviderConfig
	MappedFields oauth2MappedFields
}

func applyOAuth2Defaults(col map[string]any) {
	raw, ok := col["oauth2"].(map[string]any)
	if col["oauth2"] == nil || !ok {
		if col["oauth2"] == nil {
			raw = map[string]any{}
			col["oauth2"] = raw
		}
	}
	if raw == nil {
		return
	}
	if collectionName(col) == SuperusersCollection {
		raw["enabled"] = false
		raw["providers"] = []any{}
	}
	if _, exists := raw["enabled"]; !exists {
		raw["enabled"] = false
	}
	if raw["providers"] == nil {
		raw["providers"] = []any{}
	}
	if providers, ok := raw["providers"].([]any); ok {
		for _, el := range providers {
			pm, ok := el.(map[string]any)
			if !ok {
				continue
			}
			if v, exists := pm["clientSecret"]; exists && (v == nil || v == "") {
				delete(pm, "clientSecret")
			}
		}
	}
	mapped, ok := raw["mappedFields"].(map[string]any)
	if !ok || raw["mappedFields"] == nil {
		if raw["mappedFields"] == nil {
			raw["mappedFields"] = map[string]any{
				"id": "", "name": "", "username": "", "avatarURL": "",
			}
		}
		return
	}
	for _, key := range []string{"id", "name", "username", "avatarURL"} {
		if _, exists := mapped[key]; !exists {
			mapped[key] = ""
		}
	}
}

func oauth2Enabled(col map[string]any) bool {
	cfg, _ := col["oauth2"].(map[string]any)
	return boolVal(cfg, "enabled")
}

func oauth2ConfigFromCollection(col map[string]any) oauth2Config {
	if collectionName(col) == SuperusersCollection {
		return oauth2Config{}
	}
	cfgMap, _ := col["oauth2"].(map[string]any)
	cfg := oauth2Config{Enabled: boolVal(cfgMap, "enabled")}
	if mapped, ok := cfgMap["mappedFields"].(map[string]any); ok {
		cfg.MappedFields = oauth2MappedFields{
			ID:        strVal(mapped, "id"),
			Name:      strVal(mapped, "name"),
			Username:  strVal(mapped, "username"),
			AvatarURL: strVal(mapped, "avatarURL"),
		}
	}
	rawProviders, _ := cfgMap["providers"].([]any)
	for _, raw := range rawProviders {
		pm, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		provider, ok := parseOAuth2Provider(pm)
		if ok {
			cfg.Providers = append(cfg.Providers, provider)
		}
	}
	return cfg
}

func (cfg oauth2Config) provider(name string) (oauth2ProviderConfig, bool) {
	for _, provider := range cfg.Providers {
		if provider.Name == name {
			return provider, true
		}
	}
	return oauth2ProviderConfig{}, false
}

func parseOAuth2Provider(pm map[string]any) (oauth2ProviderConfig, bool) {
	name := strings.TrimSpace(strVal(pm, "name"))
	if name == "" {
		return oauth2ProviderConfig{}, false
	}
	defaults := defaultOAuth2Provider(name)
	cfg := oauth2ProviderConfig{
		Name:            name,
		DisplayName:     defaults.DisplayName,
		ClientID:        strVal(pm, "clientId"),
		ClientSecretEnv: strings.TrimSpace(strVal(pm, "clientSecretEnv")),
		AuthURL:         strVal(pm, "authURL"),
		TokenURL:        strVal(pm, "tokenURL"),
		UserInfoURL:     strVal(pm, "userInfoURL"),
		Scopes:          defaults.Scopes,
		PKCE:            defaults.PKCE,
	}
	if displayName := strings.TrimSpace(strVal(pm, "displayName")); displayName != "" {
		cfg.DisplayName = displayName
	}
	if cfg.AuthURL == "" {
		cfg.AuthURL = defaults.AuthURL
	}
	if cfg.TokenURL == "" {
		cfg.TokenURL = defaults.TokenURL
	}
	if cfg.UserInfoURL == "" {
		cfg.UserInfoURL = defaults.UserInfoURL
	}
	if rawScopes, exists := pm["scopes"]; exists && rawScopes != nil {
		if scopes, ok := toStringSlice(rawScopes); ok {
			cfg.Scopes = make([]string, 0, len(scopes))
			for _, scope := range scopes {
				if s, ok := scope.(string); ok && strings.TrimSpace(s) != "" {
					cfg.Scopes = append(cfg.Scopes, strings.TrimSpace(s))
				}
			}
		}
	}
	if rawPKCE, exists := pm["pkce"]; exists {
		if pkce, ok := rawPKCE.(bool); ok {
			cfg.PKCE = pkce
		}
	}
	return cfg, true
}

func defaultOAuth2Provider(name string) oauth2ProviderConfig {
	switch strings.ToLower(name) {
	case "google":
		return oauth2ProviderConfig{
			Name:        "google",
			DisplayName: "Google",
			AuthURL:     "https://accounts.google.com/o/oauth2/v2/auth",
			TokenURL:    "https://oauth2.googleapis.com/token",
			UserInfoURL: "https://www.googleapis.com/oauth2/v3/userinfo",
			Scopes:      []string{"https://www.googleapis.com/auth/userinfo.profile", "https://www.googleapis.com/auth/userinfo.email"},
			PKCE:        true,
		}
	case "github":
		return oauth2ProviderConfig{
			Name:        "github",
			DisplayName: "GitHub",
			AuthURL:     "https://github.com/login/oauth/authorize",
			TokenURL:    "https://github.com/login/oauth/access_token",
			UserInfoURL: "https://api.github.com/user",
			Scopes:      []string{"read:user", "user:email"},
			PKCE:        true,
		}
	case "oidc", "oidc2", "oidc3":
		return oauth2ProviderConfig{
			Name:        name,
			DisplayName: "OIDC",
			Scopes:      []string{"openid", "email", "profile"},
			PKCE:        true,
		}
	default:
		return oauth2ProviderConfig{
			Name:        name,
			DisplayName: name,
			Scopes:      []string{},
			PKCE:        true,
		}
	}
}
