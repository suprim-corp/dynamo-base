package api_test

import (
	"encoding/json"
	"net/http"
	"testing"
)

func oauth2TestEnv(t *testing.T) *testEnv {
	t.Helper()
	env := newEnv(t)
	env.app.SetOAuth2SecretResolver(func(name string) string {
		if name == "MOCK_OAUTH2_CLIENT_SECRET" {
			return mockOAuth2ClientSecret
		}
		return ""
	})
	return env
}

func createOAuth2Collection(t *testing.T, env *testEnv, suToken, name string, providers []any, extra map[string]any) map[string]any {
	t.Helper()
	body := map[string]any{
		"name":   name,
		"type":   "auth",
		"fields": []any{map[string]any{"name": "name", "type": "text"}, map[string]any{"name": "username", "type": "text"}},
		"oauth2": map[string]any{
			"enabled":      true,
			"providers":    providers,
			"mappedFields": map[string]any{"name": "name", "username": "username"},
		},
		"listRule":   "",
		"viewRule":   "id = @request.auth.id",
		"createRule": "",
		"updateRule": "id = @request.auth.id",
		"deleteRule": "id = @request.auth.id",
	}
	for k, v := range extra {
		body[k] = v
	}
	status, col := env.do("POST", "/api/collections", suToken, body)
	if status != http.StatusOK {
		t.Fatalf("create collection %s = %d %v", name, status, col)
	}
	return col
}

func oauth2AuthMethodProvider(t *testing.T, env *testEnv, colName, providerName string) map[string]any {
	t.Helper()
	status, methods := env.do("GET", "/api/collections/"+colName+"/auth-methods", "", nil)
	if status != http.StatusOK {
		t.Fatalf("auth-methods = %d %v", status, methods)
	}
	oauth2, _ := methods["oauth2"].(map[string]any)
	if oauth2 == nil || oauth2["enabled"] != true {
		t.Fatalf("oauth2 methods = %v, want enabled", methods["oauth2"])
	}
	providers, _ := oauth2["providers"].([]any)
	for _, raw := range providers {
		p, _ := raw.(map[string]any)
		if p["name"] == providerName {
			return p
		}
	}
	t.Fatalf("provider %q missing from auth-methods: %v", providerName, providers)
	return nil
}

func oauth2CodeForProvider(t *testing.T, mock *mockOAuth2Provider, provider map[string]any, redirectURL string) (string, string) {
	t.Helper()
	challenge, _ := provider["codeChallenge"].(string)
	verifier, _ := provider["codeVerifier"].(string)
	if challenge == "" || verifier == "" {
		t.Fatalf("provider lacks PKCE data: %v", provider)
	}
	code := mock.issueCode(challenge, redirectURL, mockOAuth2ClientID)
	return code, verifier
}

func oauth2Login(t *testing.T, env *testEnv, mock *mockOAuth2Provider, colName, providerName string, createData map[string]any) (int, map[string]any, map[string]any) {
	t.Helper()
	redirectURL := env.base + "/api/oauth2-redirect"
	provider := oauth2AuthMethodProvider(t, env, colName, providerName)
	code, verifier := oauth2CodeForProvider(t, mock, provider, redirectURL)
	body := map[string]any{
		"provider":     providerName,
		"code":         code,
		"codeVerifier": verifier,
		"redirectURL":  redirectURL,
	}
	if createData != nil {
		body["createData"] = createData
	}
	status, out := env.do("POST", "/api/collections/"+colName+"/auth-with-oauth2", "", body)
	return status, out, provider
}

func oauth2RecordCount(t *testing.T, env *testEnv, suToken, colName string) int64 {
	t.Helper()
	status, list := env.do("GET", "/api/collections/"+colName+"/records?perPage=100", suToken, nil)
	if status != http.StatusOK {
		t.Fatalf("list %s = %d %v", colName, status, list)
	}
	total, _ := list["totalItems"].(json.Number)
	count, err := total.Int64()
	if err != nil {
		t.Fatalf("totalItems = %v: %v", list["totalItems"], err)
	}
	return count
}

func toJSONString(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}
