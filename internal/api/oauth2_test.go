package api_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestOAuth2AuthMethodsAndRealtimeCodeLogin(t *testing.T) {
	env := oauth2TestEnv(t)
	su := env.loginSuperuser()
	mock := newMockOAuth2Provider(t)
	col := createOAuth2Collection(t, env, su, "oauth_users", []any{
		mockProviderConfig(mock, "mock", "/oauth/userinfo"),
	}, nil)

	provider := oauth2AuthMethodProvider(t, env, "oauth_users", "mock")
	if provider["displayName"] != "mock" || provider["codeChallengeMethod"] != "S256" {
		t.Fatalf("unexpected provider metadata: %v", provider)
	}
	if len(provider["codeVerifier"].(string)) != 43 || provider["codeChallenge"] == "" {
		t.Fatalf("invalid PKCE metadata: %v", provider)
	}
	authURL, _ := provider["authURL"].(string)
	if !strings.Contains(authURL, "code_challenge=") || !strings.HasSuffix(authURL, "&redirect_uri=") {
		t.Fatalf("authURL = %q", authURL)
	}
	if _, leaked := provider["clientSecret"]; leaked {
		t.Fatalf("clientSecret leaked in auth-methods: %v", provider)
	}

	status, login, _ := oauth2Login(t, env, mock, "oauth_users", "mock", map[string]any{"name": "Created Name"})
	if status != http.StatusOK {
		t.Fatalf("oauth login = %d %v", status, login)
	}
	token, _ := login["token"].(string)
	rec, _ := login["record"].(map[string]any)
	meta, _ := login["meta"].(map[string]any)
	if token == "" || rec["email"] != "mock@example.com" || rec["verified"] != true {
		t.Fatalf("unexpected login result: %v", login)
	}
	if rec["name"] != "Created Name" {
		t.Fatalf("createData name not applied: %v", rec)
	}
	if meta["isNew"] != true || meta["id"] != "mock-subject-1" {
		t.Fatalf("unexpected meta: %v", meta)
	}
	for _, secret := range []string{"password", "tokenKey", "clientSecret"} {
		if _, leaked := rec[secret]; leaked {
			t.Fatalf("%s leaked in login record: %v", secret, rec)
		}
	}
	recordID, _ := rec["id"].(string)
	status, ownerView := env.do("GET", "/api/collections/oauth_users/records/"+recordID, token, nil)
	if status != http.StatusOK || ownerView["email"] != "mock@example.com" {
		t.Fatalf("owner view = %d %v", status, ownerView)
	}

	redirectURL := env.base + "/api/oauth2-redirect"
	secondProvider := oauth2AuthMethodProvider(t, env, "oauth_users", "mock")
	code, verifier := oauth2CodeForProvider(t, mock, secondProvider, redirectURL)
	status, second := env.do("POST", "/api/collections/oauth_users/auth-with-oauth2", "", map[string]any{
		"provider": "mock", "code": code, "codeVerifier": verifier, "redirectURL": redirectURL,
	})
	if status != http.StatusOK {
		t.Fatalf("second oauth login = %d %v", status, second)
	}
	secondRec := second["record"].(map[string]any)
	secondMeta := second["meta"].(map[string]any)
	if secondRec["id"] != recordID || secondMeta["isNew"] != false {
		t.Fatalf("second login = %v", second)
	}
	if count := oauth2RecordCount(t, env, su, "oauth_users"); count != 1 {
		t.Fatalf("record count = %d, want 1", count)
	}

	status, storedCol := env.do("GET", "/api/collections/oauth_users", su, nil)
	if status != http.StatusOK {
		t.Fatalf("collection view = %d %v", status, storedCol)
	}
	if strings.Contains(toJSONString(storedCol), mockOAuth2ClientSecret) {
		t.Fatalf("client secret leaked in collection response")
	}
	if col["oauth2"] == nil {
		t.Fatalf("collection create missing oauth2 config")
	}
}
