package core

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/testdynamo"
)

func TestSettingsUpdateAppliesRuntimeAndPersistsOverrides(t *testing.T) {
	d := testdynamo.New(t, "dynamo_base_core_settings")
	app := New(d)
	app.SetAppInfo("Env App", "https://env.example")
	app.SetAuthPolicy(AuthPolicy{TokenTTL: time.Hour, RequestCooldown: time.Minute, MaxRequestsPerMinute: 50, MaxChallengeAttempts: 3})
	app.SetHTTPDefaults([]string{"https://env.example"}, false, 4<<20, 16<<20)
	app.SetMailer(nil)
	ctx := context.Background()
	actor := &Actor{IsSuperuser: true}

	settings, err := app.GetSettings(ctx)
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if settings.Meta.AppName != "Env App" || settings.CORS.AllowedOrigins[0] != "https://env.example" ||
		settings.Auth.RateLimitPerMinute != 50 || settings.Services.MailConfigured {
		t.Fatalf("default settings = %+v", settings)
	}
	if _, err := app.UpdateSettings(ctx, map[string]any{
		"meta":   map[string]any{"appName": "Runtime App", "appURL": "https://runtime.example/"},
		"cors":   map[string]any{"allowedOrigins": []any{"https://Runtime.Example:443/"}},
		"limits": map[string]any{"maxBodyBytes": int64(2048)},
		"logs":   map[string]any{"retentionDays": int64(5)},
		"auth":   map[string]any{"rateLimitPerMinute": int64(75), "cooldownSeconds": int64(15)},
	}, actor); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	if app.AppURL() != "https://runtime.example" || !app.AppURLConfigured() {
		t.Fatalf("runtime AppURL = %q configured=%v", app.AppURL(), app.AppURLConfigured())
	}
	appName, appURL := app.runtimeAppInfo()
	if appName != "Runtime App" || appURL != "https://runtime.example" {
		t.Fatalf("runtime app info = %q %q", appName, appURL)
	}
	policy := app.normalizedAuthPolicy()
	if policy.MaxRequestsPerMinute != 75 || policy.RequestCooldown != 15*time.Second {
		t.Fatalf("runtime auth policy = %+v", policy)
	}
	overrides, err := d.GetSettings(ctx)
	if err != nil {
		t.Fatalf("stored overrides: %v", err)
	}
	if len(overrides) == 0 || strings.Contains(toTestJSON(overrides), "clientSecret") {
		t.Fatalf("stored overrides = %v", overrides)
	}
	if _, err := app.UpdateSettings(ctx, map[string]any{}, actor); err != nil {
		t.Fatalf("empty UpdateSettings: %v", err)
	}
	if _, err := app.UpdateSettings(ctx, map[string]any{"logs": map[string]any{"enabled": true}}, &Actor{}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-superuser UpdateSettings err = %v, want ErrForbidden", err)
	}
	fresh := New(d)
	fresh.SetAppInfo("Env App", "https://env.example")
	loaded, err := fresh.GetSettings(ctx)
	if err != nil {
		t.Fatalf("fresh GetSettings: %v", err)
	}
	if loaded.Meta.AppName != "Runtime App" || loaded.Logs.RetentionDays != 5 || loaded.Limits.MaxBodyBytes != 2048 {
		t.Fatalf("fresh effective settings = %+v", loaded)
	}
}

func TestSettingsSelfHealInvalidStoredOverridesAndAppURLFlag(t *testing.T) {
	d := testdynamo.New(t, "dynamo_base_core_settings_heal")
	app := New(d)
	app.SetHTTPDefaults([]string{}, true, 4<<20, 16<<20)
	ctx := context.Background()
	defaults, err := app.GetSettings(ctx)
	if err != nil {
		t.Fatalf("GetSettings defaults: %v", err)
	}
	if app.AppURL() != defaults.Meta.AppURL || app.AppURLConfigured() {
		t.Fatalf("built-in app URL reported configured: url=%q configured=%v", app.AppURL(), app.AppURLConfigured())
	}
	if err := d.PutSettings(ctx, map[string]any{
		"cors": map[string]any{"allowedOrigins": []any{"*"}},
	}); err != nil {
		t.Fatalf("store invalid override: %v", err)
	}
	settings, err := app.GetSettings(ctx)
	if err != nil {
		t.Fatalf("GetSettings with incompatible override: %v", err)
	}
	if len(settings.CORS.AllowedOrigins) != 0 || !settings.CORS.AllowCredentials {
		t.Fatalf("incompatible override not ignored: %+v", settings.CORS)
	}
	actor := &Actor{IsSuperuser: true}
	updated, err := app.UpdateSettings(ctx, map[string]any{
		"cors": map[string]any{"allowedOrigins": []any{"https://healed.example"}},
	}, actor)
	if err != nil {
		t.Fatalf("self-heal UpdateSettings: %v", err)
	}
	if len(updated.CORS.AllowedOrigins) != 1 || updated.CORS.AllowedOrigins[0] != "https://healed.example" {
		t.Fatalf("healed origins = %+v", updated.CORS)
	}
	if _, err := app.UpdateSettings(ctx, map[string]any{
		"meta": map[string]any{"appURL": "https://configured.example"},
	}, actor); err != nil {
		t.Fatalf("set appURL: %v", err)
	}
	if app.AppURL() != "https://configured.example" || !app.AppURLConfigured() {
		t.Fatalf("configured app URL flag = %q %v", app.AppURL(), app.AppURLConfigured())
	}
}

func TestSettingsPatchValidation(t *testing.T) {
	app := New(nil)
	ctx := context.Background()
	current, err := app.GetSettings(ctx)
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	effective := cloneSettings(current)
	if _, err := applySettingsPatch(&effective, map[string]any{
		"cors": map[string]any{"allowedOrigins": []any{"*"}, "allowCredentials": true},
	}); err == nil {
		t.Fatal("wildcard origin with credentials must be rejected")
	}
	if _, err := applySettingsPatch(&effective, map[string]any{
		"maybe": map[string]any{"webhookSecret": "value"},
	}); err == nil {
		t.Fatal("unknown secret setting must be rejected")
	}
	if _, err := applySettingsPatch(&effective, map[string]any{
		"logs": map[string]any{"retentionDays": 0},
	}); err == nil {
		t.Fatal("zero retention must be rejected")
	}
	if _, err := applySettingsPatch(&effective, map[string]any{"logs": map[string]any{"enabled": true}}); err != nil {
		t.Fatalf("valid settings patch: %v", err)
	}
}

func toTestJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
