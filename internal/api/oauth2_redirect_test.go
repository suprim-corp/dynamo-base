package api_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/core"
)

func TestOAuth2RedirectPageDeliversRealtimeEvent(t *testing.T) {
	env := oauth2TestEnv(t)
	clientID, conn := connectRealtime(t, env.base)
	if status, out := env.subscribeRealtime(clientID, "", []string{"@oauth2"}); status != http.StatusNoContent {
		t.Fatalf("subscribe @oauth2 = %d %v", status, out)
	}

	resp, err := http.Get(env.base + "/api/oauth2-redirect?state=" + url.QueryEscape(clientID) + "&code=redirect-code")
	if err != nil {
		t.Fatalf("GET redirect: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Auth completed") {
		t.Fatalf("redirect page = %d %q", resp.StatusCode, body)
	}
	ev := conn.next(t, 5*time.Second)
	if ev.Event != "@oauth2" {
		t.Fatalf("event = %q, want @oauth2", ev.Event)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(ev.Data), &payload); err != nil {
		t.Fatalf("event data = %q: %v", ev.Data, err)
	}
	if payload["state"] != clientID || payload["code"] != "redirect-code" {
		t.Fatalf("event payload = %v", payload)
	}

	resp, err = http.Get(env.base + "/api/oauth2-redirect?state=" + url.QueryEscape(clientID) + "&code=second")
	if err != nil {
		t.Fatalf("replay GET redirect: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), "Authentication failed") {
		t.Fatalf("replayed state page = %q", body)
	}

	clientID2, conn2 := connectRealtime(t, env.base)
	if status, out := env.subscribeRealtime(clientID2, "", []string{"@oauth2"}); status != http.StatusNoContent {
		t.Fatalf("subscribe @oauth2 second = %d %v", status, out)
	}
	form := url.Values{"state": {clientID2}, "code": {"post-code"}}
	resp, err = http.PostForm(env.base+"/api/oauth2-redirect", form)
	if err != nil {
		t.Fatalf("POST redirect: %v", err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Auth completed") {
		t.Fatalf("POST redirect page = %d %q", resp.StatusCode, body)
	}
	ev2 := conn2.next(t, 5*time.Second)
	if ev2.Event != "@oauth2" || !strings.Contains(ev2.Data, "post-code") {
		t.Fatalf("POST redirect event = %q %s", ev2.Event, ev2.Data)
	}
}

func TestOAuth2RedirectRateLimitAndConfigValidation(t *testing.T) {
	env := oauth2TestEnv(t)
	env.app.SetAuthPolicy(core.AuthPolicy{MaxRequestsPerMinute: 2})
	for i, want := range []int{http.StatusOK, http.StatusOK, http.StatusTooManyRequests} {
		resp, err := http.Get(env.base + "/api/oauth2-redirect?state=unknown")
		if err != nil {
			t.Fatalf("redirect request %d: %v", i, err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("redirect request %d status = %d, want %d", i, resp.StatusCode, want)
		}
	}

	su := env.loginSuperuser()
	status, out := env.do("POST", "/api/collections", su, map[string]any{
		"name": "oauth_bad", "type": "auth",
		"oauth2": map[string]any{"enabled": true, "providers": []any{
			map[string]any{
				"name": "google", "clientId": "id", "clientSecret": "should-never-store",
				"clientSecretEnv": "GOOGLE_SECRET",
			},
		}},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("raw clientSecret status = %d %v, want 400", status, out)
	}
	if data, _ := out["data"].(map[string]any); data["oauth2.providers.0.clientSecret"] == nil {
		t.Fatalf("raw clientSecret field error missing: %v", out)
	}

	mock := newMockOAuth2Provider(t)
	col := createOAuth2Collection(t, env, su, "oauth_merge", []any{
		mockProviderConfig(mock, "mock", "/oauth/userinfo"),
	}, nil)
	if col["oauth2"] == nil {
		t.Fatal("missing oauth2 config")
	}
	status, merged := env.do("PATCH", "/api/collections/oauth_merge", su, map[string]any{
		"oauth2": map[string]any{"providers": []any{map[string]any{"name": "mock", "displayName": "Renamed"}}},
	})
	if status != http.StatusOK {
		t.Fatalf("patch provider = %d %v", status, merged)
	}
	oauth2Cfg, _ := merged["oauth2"].(map[string]any)
	providers, _ := oauth2Cfg["providers"].([]any)
	if len(providers) != 1 {
		t.Fatalf("merged providers = %v", providers)
	}
	provider := providers[0].(map[string]any)
	if provider["displayName"] != "Renamed" || provider["clientSecretEnv"] != "MOCK_OAUTH2_CLIENT_SECRET" ||
		provider["clientId"] != mockOAuth2ClientID || provider["tokenURL"] == "" {
		t.Fatalf("partial provider update lost fields: %v", provider)
	}
}
