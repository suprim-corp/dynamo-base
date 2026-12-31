package core

import (
	"context"
	"strings"
	"time"
)

// UpdateSettings validates and persists a settings patch, applies it locally
// and records an audit log entry.
func (a *App) UpdateSettings(ctx context.Context, patch map[string]any, actor *Actor) (Settings, error) {
	if !actor.IsSuper() {
		return Settings{}, ErrForbidden
	}
	current, err := a.GetSettings(ctx)
	if err != nil {
		return Settings{}, err
	}
	effective := cloneSettings(current)
	changed, err := applySettingsPatch(&effective, patch)
	if err != nil {
		return Settings{}, err
	}
	if len(changed) == 0 {
		return a.withSettingsServices(effective), nil
	}
	a.settingsMu.Lock()
	defaults := cloneSettings(a.settingsDefaults)
	a.settingsMu.Unlock()
	overrides := settingsOverrides(defaults, effective)
	auditEntry := map[string]any{
		"level":   "info",
		"message": "Settings updated: " + strings.Join(changed, ", "),
	}
	auditEntry, created, expires := prepareLogEntry(auditEntry, effective.Logs.RetentionDays)
	if err := a.st.PutSettingsWithLog(ctx, overrides, auditEntry, created, expires); err != nil {
		return Settings{}, err
	}
	a.settingsMu.Lock()
	cached := cloneSettings(effective)
	a.settingsCache = &cached
	a.settingsCacheExpires = time.Now().Add(settingsCacheTTL)
	applied := cloneSettings(effective)
	a.settingsApplied = &applied
	a.settingsMu.Unlock()
	a.applyRuntimeSettings(effective)
	return a.withSettingsServices(effective), nil
}
