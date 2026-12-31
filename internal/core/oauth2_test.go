package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

func TestOAuth2PKCEAndSignedState(t *testing.T) {
	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	if got := oauth2PKCEChallenge(verifier); got != "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM" {
		t.Fatalf("PKCE challenge = %q", got)
	}
	if got := oauth2PKCEVerifier(); len(got) != 43 {
		t.Fatalf("generated verifier length = %d, want 43", len(got))
	}

	env := newEmailTestEnv(t, AuthPolicy{})
	challenge := oauth2PKCEChallenge(verifier)
	state, err := env.app.newOAuth2State(env.col, "mock", challenge)
	if err != nil {
		t.Fatalf("newOAuth2State: %v", err)
	}
	if err := env.app.verifyOAuth2State(env.col, "mock", challenge, state); err != nil {
		t.Fatalf("verifyOAuth2State: %v", err)
	}
	if err := env.app.verifyOAuth2State(env.col, "other", challenge, state); !errors.Is(err, ErrOAuth2State) {
		t.Fatalf("wrong provider state err = %v, want ErrOAuth2State", err)
	}
	if err := env.app.verifyOAuth2State(env.col, "mock", challenge, state+"x"); !errors.Is(err, ErrOAuth2State) {
		t.Fatalf("tampered state err = %v, want ErrOAuth2State", err)
	}
	env.advance(oauth2StateTTL + time.Second)
	if err := env.app.verifyOAuth2State(env.col, "mock", challenge, state); !errors.Is(err, ErrOAuth2State) {
		t.Fatalf("expired state err = %v, want ErrOAuth2State", err)
	}
}

func TestOAuth2ClaimsRequireVerifiedEmail(t *testing.T) {
	user, err := oauth2UserFromClaims(map[string]any{
		"sub": "subject-1", "name": "Name", "email": "user@example.com", "email_verified": false,
	})
	if err != nil {
		t.Fatalf("oauth2UserFromClaims: %v", err)
	}
	if user.ID != "subject-1" || user.Email != "" || user.EmailVerified {
		t.Fatalf("unverified email was accepted: %+v", user)
	}
	user, err = oauth2UserFromClaims(map[string]any{
		"sub": "subject-2", "email": "verified@example.com", "email_verified": "true",
	})
	if err != nil {
		t.Fatalf("oauth2UserFromClaims string verified: %v", err)
	}
	if user.Email != "verified@example.com" || !user.EmailVerified {
		t.Fatalf("verified email missing: %+v", user)
	}
}

func TestOAuth2CollectionConfigValidationAndMerge(t *testing.T) {
	env := newEmailTestEnv(t, AuthPolicy{})
	baseProvider := map[string]any{
		"name":            "google",
		"clientId":        "client-id",
		"clientSecretEnv": "GOOGLE_CLIENT_SECRET",
	}
	_, err := env.app.CreateCollection(context.Background(), map[string]any{
		"name": "oauth_bad_secret", "type": "auth",
		"oauth2": map[string]any{"enabled": true, "providers": []any{
			map[string]any{"name": "google", "clientId": "client-id", "clientSecret": "raw-secret"},
		}},
	})
	assertValidationError(t, err, "oauth2.providers.0.clientSecret")

	col, err := env.app.CreateCollection(context.Background(), map[string]any{
		"name": "oauth_config", "type": "auth",
		"fields": []any{map[string]any{"name": "name", "type": "text"}},
		"oauth2": map[string]any{"enabled": true, "providers": []any{baseProvider}},
	})
	if err != nil {
		t.Fatalf("CreateCollection: %v", err)
	}
	cfg := oauth2ConfigFromCollection(col)
	if !cfg.Enabled || len(cfg.Providers) != 1 {
		t.Fatalf("parsed config = %+v", cfg)
	}
	provider := cfg.Providers[0]
	if provider.AuthURL != "https://accounts.google.com/o/oauth2/v2/auth" ||
		provider.TokenURL != "https://oauth2.googleapis.com/token" || !provider.PKCE {
		t.Fatalf("google defaults missing: %+v", provider)
	}

	merged := mergeOAuth2Options(col["oauth2"], map[string]any{
		"providers": []any{map[string]any{"name": "google", "displayName": "Renamed"}},
	})
	providers, _ := merged["providers"].([]any)
	got := providers[0].(map[string]any)
	if got["displayName"] != "Renamed" || got["clientSecretEnv"] != "GOOGLE_CLIENT_SECRET" || got["clientId"] != "client-id" {
		t.Fatalf("merged provider = %v", got)
	}
}

func TestOAuth2SuperusersAndProviderValidation(t *testing.T) {
	env := newEmailTestEnv(t, AuthPolicy{})
	ctx := context.Background()
	superusers := map[string]any{
		"id": "pbc_0123456789", "name": SuperusersCollection, "type": "auth",
		"oauth2": map[string]any{"enabled": true, "providers": []any{
			map[string]any{"name": "google", "clientId": "id", "clientSecretEnv": "SECRET"},
		}},
	}
	if cfg := oauth2ConfigFromCollection(superusers); cfg.Enabled || len(cfg.Providers) != 0 {
		t.Fatalf("superusers OAuth2 config was not disabled: %+v", cfg)
	}
	if _, _, _, err := env.app.AuthWithOAuth2(ctx, superusers, OAuth2AuthRequest{Provider: "google", Code: "code"}, ""); err == nil {
		t.Fatal("superusers OAuth2 login must be rejected")
	} else {
		var forbidden *ForbiddenError
		if !errors.As(err, &forbidden) {
			t.Fatalf("superusers OAuth2 login err = %v, want ForbiddenError", err)
		}
	}

	_, err := env.app.CreateCollection(ctx, map[string]any{
		"name": "oauth_empty", "type": "auth",
		"oauth2": map[string]any{"enabled": true, "providers": []any{}},
	})
	assertValidationError(t, err, "oauth2.providers")

	col, err := env.app.CreateCollection(ctx, map[string]any{
		"name": "oauth_missing_secret", "type": "auth",
		"oauth2": map[string]any{"enabled": true, "providers": []any{
			map[string]any{
				"name": "google", "clientId": "id", "clientSecretEnv": "UNSET_SECRET",
			},
		}},
	})
	if err != nil {
		t.Fatalf("CreateCollection missing secret: %v", err)
	}
	methods, err := env.app.CollectionAuthMethods(col)
	if err != nil {
		t.Fatalf("CollectionAuthMethods: %v", err)
	}
	oauth2, _ := methods["oauth2"].(map[string]any)
	if oauth2["enabled"] != false {
		t.Fatalf("auth-methods advertised unavailable OAuth2: %v", oauth2)
	}
	if providers, _ := oauth2["providers"].([]any); len(providers) != 0 {
		t.Fatalf("auth-methods advertised unconfigured provider: %v", providers)
	}
}

func TestDeleteRecordRemovesOAuth2Links(t *testing.T) {
	env := newEmailTestEnv(t, AuthPolicy{})
	ctx := context.Background()
	rec := env.signup(t, "delete-oauth@example.com", "delete-pass-1")
	id := strVal(rec, "id")
	if err := env.st.PutOAuth2LinkIfAbsent(ctx, collectionID(env.col), "mock", "subject-delete", id); err != nil {
		t.Fatalf("PutOAuth2LinkIfAbsent: %v", err)
	}
	if err := env.app.DeleteRecord(ctx, env.col, id, &Actor{IsSuperuser: true}); err != nil {
		t.Fatalf("DeleteRecord: %v", err)
	}
	if _, err := env.st.GetOAuth2Link(ctx, collectionID(env.col), "mock", "subject-delete"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("link after delete = %v, want ErrNotFound", err)
	}
}
