package core

import (
	"context"
	"errors"
	"strings"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

// OAuth2AuthRequest is the server-side OAuth2 authorization code exchange
// request sent by the SDK or a custom client.
type OAuth2AuthRequest struct {
	Provider     string
	Code         string
	CodeVerifier string
	RedirectURL  string
	State        string
	CreateData   map[string]any
	MFAID        string
}

// AuthWithOAuth2 exchanges an authorization code server-side, resolves or
// creates the linked auth record and completes login through the shared MFA
// and authRule pipeline.
func (a *App) AuthWithOAuth2(ctx context.Context, col map[string]any, req OAuth2AuthRequest, clientIP string) (string, map[string]any, map[string]any, error) {
	if !collectionIsAuth(col) {
		return "", nil, nil, ErrNotFound
	}
	if collectionName(col) == SuperusersCollection {
		return "", nil, nil, &ForbiddenError{Message: "OAuth2 is not supported for the superusers collection."}
	}
	cfg := oauth2ConfigFromCollection(col)
	if !cfg.Enabled {
		return "", nil, nil, &ForbiddenError{Message: "The collection is not configured to allow OAuth2 authentication."}
	}
	providerName := strings.TrimSpace(req.Provider)
	providerCfg, ok := cfg.provider(providerName)
	if !ok {
		return "", nil, nil, &ValidationError{Fields: map[string]string{"provider": "Missing or invalid provider."}}
	}
	code := strings.TrimSpace(req.Code)
	if code == "" {
		return "", nil, nil, &ValidationError{Fields: map[string]string{"code": "Cannot be blank."}}
	}
	verifier := strings.TrimSpace(req.CodeVerifier)
	if providerCfg.PKCE {
		if verifier == "" {
			return "", nil, nil, &ValidationError{Fields: map[string]string{"codeVerifier": "Cannot be blank."}}
		}
		if len(verifier) < 43 || len(verifier) > 128 {
			return "", nil, nil, &ValidationError{Fields: map[string]string{"codeVerifier": "Must be between 43 and 128 characters."}}
		}
	}
	if err := a.checkAuthRate("auth-with-oauth2", clientIP); err != nil {
		return "", nil, nil, err
	}
	challenge := ""
	if providerCfg.PKCE {
		challenge = oauth2PKCEChallenge(verifier)
	}
	if state := strings.TrimSpace(req.State); state != "" {
		if err := a.verifyOAuth2State(col, providerName, challenge, state); err != nil {
			return "", nil, nil, err
		}
	}
	secret := a.oauth2ClientSecret(providerCfg.ClientSecretEnv)
	if secret == "" {
		return "", nil, nil, ErrOAuth2NotConfigured
	}
	adapter := newOAuth2ProviderAdapter(providerCfg, a.oauth2HTTPClient)
	token, err := adapter.exchange(ctx, secret, code, verifier, req.RedirectURL)
	if err != nil {
		return "", nil, nil, err
	}
	user, err := adapter.fetchUser(ctx, token)
	if err != nil {
		return "", nil, nil, err
	}
	if user.ID == "" || len(user.ID) > 512 || strings.ContainsAny(user.ID, "\x00\r\n") {
		return "", nil, nil, ErrOAuth2UserInfo
	}
	rec, isNew, err := a.resolveOAuth2Record(ctx, col, cfg, providerName, user, req.CreateData)
	if err != nil {
		return "", nil, nil, err
	}
	tokenValue, presented, err := a.completeAuth(ctx, col, rec, authMethodOAuth2, req.MFAID)
	if err != nil {
		var mfaErr *MFARequiredError
		if isNew && !errors.As(err, &mfaErr) {
			a.cleanupNewOAuth2Record(ctx, col, providerName, user.ID, strVal(rec, "id"))
		}
		return "", nil, nil, err
	}
	meta := map[string]any{
		"provider":  providerName,
		"id":        user.ID,
		"name":      user.Name,
		"username":  user.Username,
		"avatarURL": user.AvatarURL,
		"email":     user.Email,
		"isNew":     isNew,
	}
	return tokenValue, presented, meta, nil
}

func (a *App) cleanupNewOAuth2Record(ctx context.Context, col map[string]any, provider, subject, recordID string) {
	if recordID == "" {
		return
	}
	_ = a.st.DeleteOAuth2LinksForRecord(ctx, collectionID(col), recordID)
	_ = a.DeleteRecord(ctx, col, recordID, &Actor{IsSuperuser: true})
}

func (a *App) resolveOAuth2Record(ctx context.Context, col map[string]any, cfg oauth2Config, provider string, user oauth2User, createData map[string]any) (map[string]any, bool, error) {
	cid := collectionID(col)
	link, err := a.st.GetOAuth2Link(ctx, cid, provider, user.ID)
	if err == nil {
		rec, recErr := a.st.GetRecord(ctx, cid, strVal(link, "recordId"))
		if recErr == nil {
			rec, recErr = a.ensureOAuth2Verified(ctx, col, rec, user)
			return rec, false, recErr
		}
		if !errors.Is(recErr, store.ErrNotFound) {
			return nil, false, recErr
		}
		_ = a.st.DeleteOAuth2Link(ctx, cid, provider, user.ID)
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, false, err
	}

	if user.Email == "" || !user.EmailVerified {
		return nil, false, ErrOAuth2EmailRequired
	}
	existing, err := a.findAuthRecordByEmail(ctx, col, user.Email)
	if err != nil {
		return nil, false, err
	}
	if existing != nil {
		rec, err := a.linkExistingOAuth2Record(ctx, col, provider, user, existing)
		return rec, false, err
	}
	return a.createOAuth2Record(ctx, col, cfg, provider, user, createData)
}

func (a *App) ensureOAuth2Verified(ctx context.Context, col, rec map[string]any, user oauth2User) (map[string]any, error) {
	if boolVal(rec, "verified") {
		return rec, nil
	}
	if !user.EmailVerified || !strings.EqualFold(strVal(rec, "email"), user.Email) {
		return rec, nil
	}
	updated, err := a.patchAuthRecord(ctx, col, strVal(rec, "id"), map[string]any{"verified": true})
	if err != nil {
		return nil, err
	}
	return updated, nil
}
