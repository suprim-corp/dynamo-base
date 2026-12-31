package api_test

import (
	"net/http"
	"testing"
)

func TestOAuth2GoogleAndGitHubAdapters(t *testing.T) {
	env := oauth2TestEnv(t)
	su := env.loginSuperuser()
	mock := newMockOAuth2Provider(t)
	createOAuth2Collection(t, env, su, "oauth_providers", []any{
		mockProviderConfig(mock, "google", "/google/userinfo"),
		mockProviderConfig(mock, "github", "/github/user"),
	}, nil)

	status, googleLogin, _ := oauth2Login(t, env, mock, "oauth_providers", "google", nil)
	if status != http.StatusOK {
		t.Fatalf("google login = %d %v", status, googleLogin)
	}
	googleRec := googleLogin["record"].(map[string]any)
	googleMeta := googleLogin["meta"].(map[string]any)
	if googleRec["email"] != "google@example.com" || googleRec["verified"] != true || googleRec["name"] != "Google User" {
		t.Fatalf("google record = %v", googleRec)
	}
	if googleMeta["id"] != "google-subject-1" {
		t.Fatalf("google meta = %v", googleMeta)
	}

	status, githubLogin, _ := oauth2Login(t, env, mock, "oauth_providers", "github", nil)
	if status != http.StatusOK {
		t.Fatalf("github login = %d %v", status, githubLogin)
	}
	githubRec := githubLogin["record"].(map[string]any)
	githubMeta := githubLogin["meta"].(map[string]any)
	if githubRec["email"] != "github@example.com" || githubRec["verified"] != true {
		t.Fatalf("github record = %v", githubRec)
	}
	if githubRec["name"] != "GitHub User" || githubRec["username"] != "octocat" {
		t.Fatalf("github mapped fields = %v", githubRec)
	}
	if githubMeta["id"] != "12345" || githubMeta["username"] != "octocat" {
		t.Fatalf("github meta = %v", githubMeta)
	}
}

func TestOAuth2LinksVerifiedEmailAndResetsUnverifiedRecord(t *testing.T) {
	env := oauth2TestEnv(t)
	su := env.loginSuperuser()
	mock := newMockOAuth2Provider(t)
	createOAuth2Collection(t, env, su, "oauth_link", []any{
		mockProviderConfig(mock, "mock", "/oauth/userinfo"),
	}, nil)

	status, verifiedRec := env.do("POST", "/api/collections/oauth_link/records", "", map[string]any{
		"email": "verified@example.com", "password": "verified-pass-1", "passwordConfirm": "verified-pass-1", "name": "Verified",
	})
	if status != http.StatusOK {
		t.Fatalf("signup verified = %d %v", status, verifiedRec)
	}
	verifiedID := verifiedRec["id"].(string)
	if status, out := env.do("PATCH", "/api/collections/oauth_link/records/"+verifiedID, su, map[string]any{"verified": true}); status != http.StatusOK {
		t.Fatalf("verify record = %d %v", status, out)
	}
	mock.setUserInfo(`{"sub":"verified-subject","name":"OAuth Verified","email":"verified@example.com","email_verified":true}`)
	status, linkLogin, _ := oauth2Login(t, env, mock, "oauth_link", "mock", nil)
	if status != http.StatusOK {
		t.Fatalf("verified email link login = %d %v", status, linkLogin)
	}
	if linkLogin["meta"].(map[string]any)["isNew"] != false || linkLogin["record"].(map[string]any)["id"] != verifiedID {
		t.Fatalf("verified email login did not link existing record: %v", linkLogin)
	}

	status, victim := env.do("POST", "/api/collections/oauth_link/records", "", map[string]any{
		"email": "victim@example.com", "password": "attacker-pass-1", "passwordConfirm": "attacker-pass-1", "name": "Victim",
	})
	if status != http.StatusOK {
		t.Fatalf("signup victim = %d %v", status, victim)
	}
	victimID := victim["id"].(string)
	status, attackerLogin := env.do("POST", "/api/collections/oauth_link/auth-with-password", "", map[string]any{
		"identity": "victim@example.com", "password": "attacker-pass-1",
	})
	if status != http.StatusOK {
		t.Fatalf("attacker login = %d %v", status, attackerLogin)
	}
	attackerToken := attackerLogin["token"].(string)
	mock.setUserInfo(`{"sub":"victim-subject","name":"Victim OAuth","email":"victim@example.com","email_verified":true}`)
	status, victimOAuth, _ := oauth2Login(t, env, mock, "oauth_link", "mock", nil)
	if status != http.StatusOK {
		t.Fatalf("victim oauth login = %d %v", status, victimOAuth)
	}
	victimRec := victimOAuth["record"].(map[string]any)
	if victimRec["id"] != victimID || victimRec["verified"] != true || victimOAuth["meta"].(map[string]any)["isNew"] != false {
		t.Fatalf("victim record = %v meta=%v", victimRec, victimOAuth["meta"])
	}
	status, _ = env.do("POST", "/api/collections/oauth_link/auth-with-password", "", map[string]any{
		"identity": "victim@example.com", "password": "attacker-pass-1",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("old attacker password status = %d, want 400", status)
	}
	status, _ = env.do("POST", "/api/collections/oauth_link/auth-refresh", attackerToken, nil)
	if status == http.StatusOK {
		t.Fatalf("attacker token stayed valid after OAuth reset")
	}
	if count := oauth2RecordCount(t, env, su, "oauth_link"); count != 2 {
		t.Fatalf("record count = %d, want 2", count)
	}
}
