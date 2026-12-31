package core

import (
	"context"
	"errors"
	"strings"
	"time"
)

// UpdateSettings validates and persists a settings patch, applies it locally
// and records an audit log entry. Concurrent writers are retried against the
// latest stored revision so disjoint patches do not silently overwrite.
func (a *App) UpdateSettings(ctx context.Context, patch map[string]any, actor *Actor) (Settings, error) {
	if !actor.IsSuper() {
		return Settings{}, ErrForbidden
	}
	a.settingsMu.Lock()
	defaults := cloneSettings(a.settingsDefaults)
	a.settingsMu.Unlock()

	for attempt := 0; attempt < 5; attempt++ {
		overrides, rev, err := a.st.GetSettingsWithRev(ctx)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return Settings{}, err
		}
		if errors.Is(err, ErrNotFound) {
			overrides, rev = nil, ""
		}
		effective := applyStoredOverrides(defaults, overrides)
		changed, err := applySettingsPatch(&effective, patch)
		if err != nil {
			return Settings{}, err
		}
		if len(changed) == 0 {
			return a.withSettingsServices(effective), nil
		}
		nextOverrides := settingsOverrides(defaults, effective)
		auditEntry := map[string]any{
			"level":   "info",
			"message": "Settings updated: " + strings.Join(changed, ", "),
		}
		auditEntry, created, expires := prepareLogEntry(auditEntry, effective.Logs.RetentionDays)
		err = a.st.PutSettingsWithLog(ctx, nextOverrides, auditEntry, created, expires, rev)
		if errors.Is(err, ErrConflict) {
			continue
		}
		if err != nil {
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
	return Settings{}, ErrConflict
}
