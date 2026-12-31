package core

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

func (p *oauth2ProviderAdapter) fetchGitHubUser(ctx context.Context, raw map[string]any, token oauth2Token) (oauth2User, error) {
	id := oauth2ClaimString(raw["id"])
	if id == "" {
		return oauth2User{}, fmt.Errorf("%w: missing user id", ErrOAuth2UserInfo)
	}
	user := oauth2User{
		ID:        id,
		Name:      strVal(raw, "name"),
		Username:  strVal(raw, "login"),
		AvatarURL: strVal(raw, "avatar_url"),
	}
	endpoint := strings.TrimRight(p.cfg.UserInfoURL, "/") + "/emails"
	emails, status, err := p.fetchJSONArray(ctx, endpoint, token.AccessToken)
	if err != nil {
		return oauth2User{}, err
	}
	if status < 200 || status >= 300 {
		return user, nil
	}
	for _, item := range emails {
		em, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if boolVal(em, "verified") && boolVal(em, "primary") {
			user.Email = strVal(em, "email")
			user.EmailVerified = user.Email != ""
			break
		}
	}
	return user, nil
}

func oauth2UserFromClaims(raw map[string]any) (oauth2User, error) {
	id := strVal(raw, "sub")
	if id == "" {
		id = oauth2ClaimString(raw["id"])
	}
	if id == "" {
		id = oauth2ClaimString(raw["user_id"])
	}
	if id == "" {
		return oauth2User{}, fmt.Errorf("%w: missing subject", ErrOAuth2UserInfo)
	}
	user := oauth2User{
		ID:        id,
		Name:      strVal(raw, "name"),
		Username:  strVal(raw, "preferred_username"),
		AvatarURL: strVal(raw, "picture"),
	}
	if claimTrue(raw["email_verified"]) {
		user.Email = strVal(raw, "email")
		user.EmailVerified = user.Email != ""
	}
	return user, nil
}

func oauth2ClaimString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int64:
		return strconv.FormatInt(x, 10)
	}
	return ""
}

func claimTrue(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return strings.EqualFold(strings.TrimSpace(x), "true")
	case json.Number:
		n, _ := x.Int64()
		return n == 1
	}
	return false
}

func oauth2PKCEChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func oauth2PKCEVerifier() string {
	return randomString(43, tokenAlphabet)
}

func (a *App) newOAuth2State(col map[string]any, provider, challenge string) (string, error) {
	secret := authTokenSecret(col)
	if secret == "" {
		return "", errors.New("missing collection auth token secret")
	}
	nonce := randomString(24, tokenAlphabet)
	expires := a.authNow().Add(oauth2StateTTL).Unix()
	payload := fmt.Sprintf("%d.%s", expires, nonce)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(collectionID(col) + "\x00" + provider + "\x00" + challenge + "\x00" + payload))
	return "v1." + payload + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

func (a *App) verifyOAuth2State(col map[string]any, provider, challenge, state string) error {
	parts := strings.Split(state, ".")
	if len(parts) != 4 || parts[0] != "v1" {
		return ErrOAuth2State
	}
	expires, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || expires <= a.authNow().Unix() {
		return ErrOAuth2State
	}
	payload := parts[1] + "." + parts[2]
	mac := hmac.New(sha256.New, []byte(authTokenSecret(col)))
	_, _ = mac.Write([]byte(collectionID(col) + "\x00" + provider + "\x00" + challenge + "\x00" + payload))
	expected := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(expected), []byte(parts[3])) {
		return ErrOAuth2State
	}
	return nil
}

func (a *App) oauth2ClientSecret(name string) string {
	if a.oauth2SecretResolver != nil {
		return a.oauth2SecretResolver(name)
	}
	return os.Getenv(name)
}
