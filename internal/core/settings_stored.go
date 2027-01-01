package core

// applyStoredOverrides merges valid persisted overrides onto defaults. Invalid
// groups (for example a stored wildcard origin that conflicts with an env
// change enabling credentials) are ignored so the runtime stays safe and a
// later PATCH can rewrite the item.
func applyStoredOverrides(defaults Settings, overrides map[string]any) Settings {
	effective := cloneSettings(defaults)
	if len(overrides) == 0 {
		return effective
	}
	for _, group := range []string{"meta", "cors", "limits", "logs", "auth", "batch"} {
		raw, ok := overrides[group]
		if !ok {
			continue
		}
		candidate := cloneSettings(effective)
		if _, err := applySettingsPatchWithOptions(&candidate, map[string]any{group: raw}, false); err != nil {
			continue
		}
		if group == "cors" && containsString(candidate.CORS.AllowedOrigins, "*") && candidate.CORS.AllowCredentials {
			continue
		}
		effective = candidate
	}
	if containsString(effective.CORS.AllowedOrigins, "*") && effective.CORS.AllowCredentials {
		effective.CORS = cloneSettings(defaults).CORS
	}
	return effective
}
