package api_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/suprim-corp/dynamo-base/internal/core"
)

func TestOAuth2ValidationStateProviderFailureAndRateLimit(t *testing.T) {
	env := oauth2TestEnv(t)
	su := env.loginSuperuser()
	mock := newMockOAuth2Provider(t)
	createOAuth2Collection(t, env, su, "oauth_errors", []any{
		mockProviderConfig(mock, "mock", "/oauth/userinfo"),
	}, nil)
	redirectURL := env.base + "/api/oauth2-redirect"

	status, out := env.do("POST", "/api/collections/oauth_errors/auth-with-oauth2", "", map[string]any{
		"provider": "mock", "redirectURL": redirectURL,
	})
	if status != http.StatusBadRequest {
		t.Fatalf("missing code status = %d %v, want 400", status, out)
	}
	if data, _ := out["data"].(map[string]any); data["code"] == nil {
		t.Fatalf("missing code field error: %v", out)
	}

	status, out = env.do("POST", "/api/collections/oauth_errors/auth-with-oauth2", "", map[string]any{
		"provider": "mock", "code": "any", "redirectURL": redirectURL,
	})
	if status != http.StatusBadRequest {
		t.Fatalf("missing verifier status = %d %v, want 400", status, out)
	}
	if data, _ := out["data"].(map[string]any); data["codeVerifier"] == nil {
		t.Fatalf("missing codeVerifier field error: %v", out)
	}

	status, out = env.do("POST", "/api/collections/oauth_errors/auth-with-oauth2", "", map[string]any{
		"provider": "mock", "code": "any", "codeVerifier": strings.Repeat("a", 43),
		"redirectURL": redirectURL, "state": "not-a-valid-state",
	})
	if status != http.StatusBadRequest || out["message"] != "Invalid or expired OAuth2 state." {
		t.Fatalf("invalid state = %d %v", status, out)
	}

	status, out = env.do("POST", "/api/collections/oauth_errors/auth-with-oauth2", "", map[string]any{
		"provider": "mock", "code": "any", "codeVerifier": strings.Repeat("a", 43),
		"redirectURL": "http://evil.example/api/oauth2-redirect",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("bad redirect origin status = %d %v, want 400", status, out)
	}
	if data, _ := out["data"].(map[string]any); data["redirectURL"] == nil {
		t.Fatalf("redirectURL field error missing: %v", out)
	}

	provider := oauth2AuthMethodProvider(t, env, "oauth_errors", "mock")
	state := provider["state"].(string)
	code, verifier := oauth2CodeForProvider(t, mock, provider, redirectURL)
	status, out = env.do("POST", "/api/collections/oauth_errors/auth-with-oauth2", "", map[string]any{
		"provider": "mock", "code": code, "codeVerifier": verifier,
		"redirectURL": redirectURL, "state": state,
	})
	if status != http.StatusOK {
		t.Fatalf("signed state login = %d %v", status, out)
	}

	env.app.SetOAuth2RedirectURLs([]string{"https://allowed.example/api/oauth2-redirect"})
	status, out = env.do("POST", "/api/collections/oauth_errors/auth-with-oauth2", "", map[string]any{
		"provider": "mock", "code": "any", "codeVerifier": strings.Repeat("a", 43), "redirectURL": redirectURL,
	})
	if status != http.StatusBadRequest {
		t.Fatalf("allowlist rejection = %d %v, want 400", status, out)
	}
	env.app.SetOAuth2RedirectURLs(nil)

	mock.setFailToken(true)
	status, failOut, _ := oauth2Login(t, env, mock, "oauth_errors", "mock", nil)
	if status != http.StatusBadRequest || failOut["message"] != "Failed to fetch OAuth2 token." {
		t.Fatalf("token exchange failure = %d %v", status, failOut)
	}
	encoded := toJSONString(failOut)
	for _, secret := range []string{mockOAuth2ClientSecret, "mock failure"} {
		if strings.Contains(encoded, secret) {
			t.Fatalf("provider failure leaked %q: %v", secret, failOut)
		}
	}

	env.app.SetAuthPolicy(core.AuthPolicy{MaxRequestsPerMinute: 2})
	for i := range 2 {
		if status, out, _ := oauth2Login(t, env, mock, "oauth_errors", "mock", nil); status != http.StatusBadRequest {
			t.Fatalf("rate attempt %d = %d %v, want 400", i, status, out)
		}
	}
	if status, out, _ := oauth2Login(t, env, mock, "oauth_errors", "mock", nil); status != http.StatusTooManyRequests {
		t.Fatalf("rate limit status = %d %v, want 429", status, out)
	}
}

func TestOAuth2SuperusersCollectionRejectsOAuth2(t *testing.T) {
	env := oauth2TestEnv(t)
	su := env.loginSuperuser()
	mock := newMockOAuth2Provider(t)
	status, updated := env.do("PATCH", "/api/collections/_superusers", su, map[string]any{
		"oauth2": map[string]any{
			"enabled": true,
			"providers": []any{
				mockProviderConfig(mock, "mock", "/oauth/userinfo"),
			},
		},
	})
	if status != http.StatusOK {
		t.Fatalf("patch superusers OAuth2 = %d %v", status, updated)
	}
	oauth2, _ := updated["oauth2"].(map[string]any)
	if oauth2 == nil || oauth2["enabled"] != false {
		t.Fatalf("superusers OAuth2 was not force-disabled: %v", updated["oauth2"])
	}
	if providers, _ := oauth2["providers"].([]any); len(providers) != 0 {
		t.Fatalf("superusers OAuth2 providers were not cleared: %v", providers)
	}
	status, methods := env.do("GET", "/api/collections/_superusers/auth-methods", "", nil)
	if status != http.StatusOK {
		t.Fatalf("superusers auth-methods = %d %v", status, methods)
	}
	if methodsOAuth2, _ := methods["oauth2"].(map[string]any); methodsOAuth2["enabled"] != false {
		t.Fatalf("superusers auth-methods advertised OAuth2: %v", methods["oauth2"])
	}
	status, out := env.do("POST", "/api/collections/_superusers/auth-with-oauth2", "", map[string]any{
		"provider": "mock", "code": "any", "codeVerifier": strings.Repeat("a", 43),
		"redirectURL": env.base + "/api/oauth2-redirect",
	})
	if status != http.StatusForbidden {
		t.Fatalf("superusers auth-with-oauth2 = %d %v, want 403", status, out)
	}
}

func TestOAuth2CreateRuleForbidsNewSignupButAllowsLinkedLogin(t *testing.T) {
	env := oauth2TestEnv(t)
	su := env.loginSuperuser()
	mock := newMockOAuth2Provider(t)
	createOAuth2Collection(t, env, su, "oauth_closed", []any{
		mockProviderConfig(mock, "mock", "/oauth/userinfo"),
	}, map[string]any{"createRule": nil})

	status, out, _ := oauth2Login(t, env, mock, "oauth_closed", "mock", nil)
	if status != http.StatusForbidden {
		t.Fatalf("closed signup status = %d %v, want 403", status, out)
	}
	if count := oauth2RecordCount(t, env, su, "oauth_closed"); count != 0 {
		t.Fatalf("closed signup created %d records", count)
	}

	status, existing := env.do("POST", "/api/collections/oauth_closed/records", su, map[string]any{
		"email": "allowed@example.com", "password": "allowed-pass-1", "passwordConfirm": "allowed-pass-1", "verified": true,
	})
	if status != http.StatusOK {
		t.Fatalf("superuser create existing = %d %v", status, existing)
	}
	existingID := existing["id"].(string)
	mock.setUserInfo(`{"sub":"allowed-subject","name":"Allowed","email":"allowed@example.com","email_verified":true}`)
	status, out, _ = oauth2Login(t, env, mock, "oauth_closed", "mock", nil)
	if status != http.StatusOK {
		t.Fatalf("existing linked login = %d %v", status, out)
	}
	if out["record"].(map[string]any)["id"] != existingID {
		t.Fatalf("linked login returned different record: %v", out)
	}
	if count := oauth2RecordCount(t, env, su, "oauth_closed"); count != 1 {
		t.Fatalf("record count = %d, want 1", count)
	}
}
