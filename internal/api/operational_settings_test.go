package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestOperationalEndpointsRequireSuperuser(t *testing.T) {
	env := newEnv(t)
	env.loginSuperuser()
	for _, path := range []string{"/api/settings", "/api/logs", "/api/backups"} {
		if status, out := env.do("GET", path, "", nil); status != http.StatusForbidden {
			t.Fatalf("GET %s anonymous = %d %v, want 403", path, status, out)
		}
		if status, out := env.do("GET", path, "bad-token", nil); status != http.StatusForbidden {
			t.Fatalf("GET %s bad token = %d %v, want 403", path, status, out)
		}
	}
	if status, out := env.do("PATCH", "/api/settings", "", map[string]any{"logs": map[string]any{"enabled": false}}); status != http.StatusForbidden {
		t.Fatalf("PATCH settings anonymous = %d %v, want 403", status, out)
	}
}

func TestSettingsCRUDValidationRedactionAndAudit(t *testing.T) {
	env := newEnv(t)
	su := env.loginSuperuser()
	status, settings := env.do("GET", "/api/settings", su, nil)
	if status != http.StatusOK {
		t.Fatalf("GET settings = %d %v", status, settings)
	}
	meta := settings["meta"].(map[string]any)
	if meta["appName"] != "DynamoBase" || meta["appURL"] == "" {
		t.Fatalf("default meta = %v", meta)
	}
	services := settings["services"].(map[string]any)
	if services["mailConfigured"] != false || services["fileStorageConfigured"] != true {
		t.Fatalf("services = %v", services)
	}
	if encoded := toJSONString(settings); strings.Contains(strings.ToLower(encoded), "secret") {
		t.Fatalf("settings response contains secret-like field: %s", encoded)
	}

	patch := map[string]any{
		"meta":   map[string]any{"appName": "Ops Console", "appURL": "https://ops.example.com/"},
		"cors":   map[string]any{"allowedOrigins": []any{"https://App.Example.com/", "https://app.example.com"}},
		"limits": map[string]any{"maxBodyBytes": json.Number("2048")},
		"logs":   map[string]any{"retentionDays": json.Number("7"), "enabled": true},
		"auth":   map[string]any{"rateLimitPerMinute": json.Number("30"), "cooldownSeconds": json.Number("5")},
	}
	status, updated := env.do("PATCH", "/api/settings", su, patch)
	if status != http.StatusOK {
		t.Fatalf("PATCH settings = %d %v", status, updated)
	}
	if updated["meta"].(map[string]any)["appURL"] != "https://ops.example.com" {
		t.Fatalf("updated meta = %v", updated["meta"])
	}
	origins := updated["cors"].(map[string]any)["allowedOrigins"].([]any)
	if len(origins) != 1 || origins[0] != "https://app.example.com" {
		t.Fatalf("normalized origins = %v", origins)
	}
	if updated["limits"].(map[string]any)["maxBodyBytes"].(json.Number) != "2048" {
		t.Fatalf("limits = %v", updated["limits"])
	}
	if updated["logs"].(map[string]any)["retentionDays"].(json.Number) != "7" {
		t.Fatalf("logs = %v", updated["logs"])
	}
	if updated["auth"].(map[string]any)["rateLimitPerMinute"].(json.Number) != "30" {
		t.Fatalf("auth = %v", updated["auth"])
	}
	status, reread := env.do("GET", "/api/settings", su, nil)
	if status != http.StatusOK || toJSONString(reread) != toJSONString(updated) {
		t.Fatalf("GET after PATCH = %d %v, want %v", status, reread, updated)
	}

	for _, tc := range []struct {
		name  string
		patch map[string]any
		field string
	}{
		{"unknown", map[string]any{"bogus": true}, "bogus"},
		{"secret field", map[string]any{"auth": map[string]any{"clientSecret": "do-not-echo-value"}}, "auth.clientSecret"},
		{"readonly services", map[string]any{"services": map[string]any{"mailConfigured": true}}, "services"},
		{"invalid range", map[string]any{"logs": map[string]any{"retentionDays": 0}}, "logs.retentionDays"},
		{"invalid type", map[string]any{"cors": map[string]any{"allowedOrigins": "https://app.example.com"}}, "cors.allowedOrigins"},
		{"invalid app url", map[string]any{"meta": map[string]any{"appURL": "ftp://example.com"}}, "meta.appURL"},
	} {
		status, out := env.do("PATCH", "/api/settings", su, tc.patch)
		if status != http.StatusBadRequest {
			t.Fatalf("%s status = %d %v, want 400", tc.name, status, out)
		}
		if data, _ := out["data"].(map[string]any); data[tc.field] == nil {
			t.Fatalf("%s field error %q missing: %v", tc.name, tc.field, out)
		}
		if strings.Contains(toJSONString(out), "do-not-echo-value") {
			t.Fatalf("secret value echoed in error: %v", out)
		}
	}
	status, untouched := env.do("GET", "/api/settings", su, nil)
	if status != http.StatusOK || untouched["logs"].(map[string]any)["retentionDays"].(json.Number) != "7" {
		t.Fatalf("invalid patches mutated settings: %v", untouched)
	}

	status, logs := env.do("GET", "/api/logs?limit=100", su, nil)
	if status != http.StatusOK {
		t.Fatalf("GET logs = %d %v", status, logs)
	}
	foundAudit := false
	for _, raw := range logs["items"].([]any) {
		item := raw.(map[string]any)
		if msg, _ := item["message"].(string); strings.HasPrefix(msg, "Settings updated:") {
			foundAudit = true
			if strings.Contains(toJSONString(item), su) {
				t.Fatalf("audit log leaked auth token: %v", item)
			}
		}
	}
	if !foundAudit {
		t.Fatalf("settings update audit log missing: %v", logs)
	}
}

func TestSettingsApplyCORSToRuntimeAndBodyLimit(t *testing.T) {
	env := newEnv(t)
	su := env.loginSuperuser()
	status, _ := env.do("PATCH", "/api/settings", su, map[string]any{
		"cors":   map[string]any{"allowedOrigins": []any{"https://dynamic.example"}},
		"limits": map[string]any{"maxBodyBytes": 1024},
	})
	if status != http.StatusOK {
		t.Fatalf("PATCH settings = %d", status)
	}
	req, err := http.NewRequest(http.MethodOptions, env.base+"/api/collections", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "https://dynamic.example")
	req.Header.Set("Access-Control-Request-Method", "GET")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || resp.Header.Get("Access-Control-Allow-Origin") != "https://dynamic.example" {
		t.Fatalf("dynamic CORS preflight = %d origin=%q", resp.StatusCode, resp.Header.Get("Access-Control-Allow-Origin"))
	}

	payload := map[string]any{"name": strings.Repeat("x", 1500)}
	body, _ := json.Marshal(payload)
	req, err = http.NewRequest(http.MethodPost, env.base+"/api/collections", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", su)
	req.Header.Set("Content-Type", "application/json")
	req.ContentLength = int64(len(body))
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("dynamic body limit status = %d %v, want 413", resp.StatusCode, out)
	}
}
