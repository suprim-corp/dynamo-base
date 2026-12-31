package core

import (
	"fmt"
	"net/url"
	"strings"
)

func validateOAuth2Options(col map[string]any, verr *ValidationError) {
	raw, exists := col["oauth2"]
	if !exists || raw == nil {
		return
	}
	cfgMap, ok := raw.(map[string]any)
	if !ok {
		verr.add("oauth2", "Must be an object.")
		return
	}
	enabled := boolVal(cfgMap, "enabled")
	if collectionName(col) == SuperusersCollection {
		if enabled {
			verr.add("oauth2.enabled", "OAuth2 is not supported for the superusers collection.")
		}
		if providers, ok := cfgMap["providers"].([]any); ok && len(providers) > 0 {
			verr.add("oauth2.providers", "OAuth2 is not supported for the superusers collection.")
		}
	}
	if mappedRaw, exists := cfgMap["mappedFields"]; exists && mappedRaw != nil {
		mapped, ok := mappedRaw.(map[string]any)
		if !ok {
			verr.add("oauth2.mappedFields", "Must be an object.")
		} else {
			for _, key := range []string{"id", "name", "username", "avatarURL"} {
				if v, exists := mapped[key]; exists && v != nil {
					if _, ok := v.(string); !ok {
						verr.add("oauth2.mappedFields."+key, "Must be a string.")
					}
				}
			}
		}
	}

	providersRaw, exists := cfgMap["providers"]
	if !exists || providersRaw == nil {
		if enabled {
			verr.add("oauth2.providers", "At least one provider is required when OAuth2 is enabled.")
		}
		return
	}
	providers, ok := providersRaw.([]any)
	if !ok {
		verr.add("oauth2.providers", "Must be an array.")
		return
	}
	if enabled && len(providers) == 0 {
		verr.add("oauth2.providers", "At least one provider is required when OAuth2 is enabled.")
	}
	seen := map[string]bool{}
	for i, rawProvider := range providers {
		pm, ok := rawProvider.(map[string]any)
		if !ok {
			verr.add(fmt.Sprintf("oauth2.providers.%d", i), "Must be an object.")
			continue
		}
		prefix := fmt.Sprintf("oauth2.providers.%d", i)
		name := strings.TrimSpace(strVal(pm, "name"))
		if name == "" {
			verr.add(prefix+".name", "Cannot be blank.")
			continue
		}
		if !oauth2ProviderNameRegex.MatchString(name) {
			verr.add(prefix+".name", "Invalid provider name.")
		}
		if seen[name] {
			verr.add(prefix+".name", "The provider is already registered.")
			continue
		}
		seen[name] = true
		if rawSecret, hasRawSecret := pm["clientSecret"]; hasRawSecret && rawSecret != nil {
			if secret, ok := rawSecret.(string); !ok || secret != "" {
				verr.add(prefix+".clientSecret", "Client secrets are not persisted; use clientSecretEnv.")
			}
		}
		if !enabled {
			continue
		}
		if strVal(pm, "clientId") == "" {
			verr.add(prefix+".clientId", "Cannot be blank.")
		}
		envName := strings.TrimSpace(strVal(pm, "clientSecretEnv"))
		if envName == "" {
			verr.add(prefix+".clientSecretEnv", "Cannot be blank.")
		} else if !oauth2EnvPattern.MatchString(envName) {
			verr.add(prefix+".clientSecretEnv", "Must be a valid environment variable name.")
		}
		cfg, _ := parseOAuth2Provider(pm)
		for field, value := range map[string]string{
			"authURL":     cfg.AuthURL,
			"tokenURL":    cfg.TokenURL,
			"userInfoURL": cfg.UserInfoURL,
		} {
			if value == "" {
				verr.add(prefix+"."+field, "Cannot be blank.")
			} else if err := validateHTTPURL(value); err != nil {
				verr.add(prefix+"."+field, err.Error())
			}
		}
		if rawScopes, exists := pm["scopes"]; exists && rawScopes != nil {
			switch scopes := rawScopes.(type) {
			case []any:
				for j, scope := range scopes {
					if _, ok := scope.(string); !ok {
						verr.add(fmt.Sprintf("%s.scopes.%d", prefix, j), "Must be a string.")
					}
				}
			case []string:
				// normalized by parseOAuth2Provider
			default:
				verr.add(prefix+".scopes", "Must be an array of strings.")
			}
		}
		if rawPKCE, exists := pm["pkce"]; exists && rawPKCE != nil {
			if _, ok := rawPKCE.(bool); !ok {
				verr.add(prefix+".pkce", "Must be a boolean.")
			}
		}
	}
}

func validateHTTPURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return fmt.Errorf("must be a valid URL")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("must use http or https")
	}
	if parsed.User != nil {
		return fmt.Errorf("must not contain userinfo")
	}
	return nil
}

// mergeOAuth2Options merges a collection OAuth2 patch while preserving
// provider fields omitted in partial provider updates.
func mergeOAuth2Options(existing, patch any) map[string]any {
	oldMap, _ := existing.(map[string]any)
	newMap, _ := patch.(map[string]any)
	out := cloneMap(oldMap)
	if newMap == nil {
		return out
	}
	for key, value := range newMap {
		switch key {
		case "mappedFields":
			oldMapped, _ := out["mappedFields"].(map[string]any)
			patchMapped, _ := value.(map[string]any)
			merged := cloneMap(oldMapped)
			for mk, mv := range patchMapped {
				merged[mk] = mv
			}
			out[key] = merged
		case "providers":
			oldProviders, _ := out["providers"].([]any)
			patchProviders, ok := value.([]any)
			if !ok {
				out[key] = value
				continue
			}
			oldByName := map[string]map[string]any{}
			for _, raw := range oldProviders {
				if pm, ok := raw.(map[string]any); ok {
					oldByName[strVal(pm, "name")] = pm
				}
			}
			merged := make([]any, 0, len(patchProviders))
			for _, raw := range patchProviders {
				pm, ok := raw.(map[string]any)
				if !ok {
					merged = append(merged, raw)
					continue
				}
				item := cloneMap(oldByName[strVal(pm, "name")])
				for pk, pv := range pm {
					item[pk] = pv
				}
				merged = append(merged, item)
			}
			out[key] = merged
		default:
			out[key] = value
		}
	}
	return out
}
