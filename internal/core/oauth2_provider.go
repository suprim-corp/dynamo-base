package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	oauth2StateTTL        = 10 * time.Minute
	oauth2MaxResponseSize = 1 << 20
)

type oauth2User struct {
	ID            string
	Name          string
	Username      string
	AvatarURL     string
	Email         string
	EmailVerified bool
}

type oauth2Token struct {
	AccessToken string
	TokenType   string
	ExpiresIn   int64
}

type oauth2ProviderAdapter struct {
	cfg    oauth2ProviderConfig
	client *http.Client
}

func newOAuth2ProviderAdapter(cfg oauth2ProviderConfig, client *http.Client) *oauth2ProviderAdapter {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &oauth2ProviderAdapter{cfg: cfg, client: client}
}

func (p *oauth2ProviderAdapter) authURL(state, challenge string) string {
	parsed, err := url.Parse(p.cfg.AuthURL)
	if err != nil {
		return ""
	}
	q := parsed.Query()
	q.Set("response_type", "code")
	q.Set("client_id", p.cfg.ClientID)
	q.Set("state", state)
	if len(p.cfg.Scopes) > 0 {
		q.Set("scope", strings.Join(p.cfg.Scopes, " "))
	}
	if p.cfg.PKCE {
		q.Set("code_challenge", challenge)
		q.Set("code_challenge_method", "S256")
	}
	parsed.RawQuery = q.Encode()
	return parsed.String() + "&redirect_uri="
}

func (p *oauth2ProviderAdapter) exchange(ctx context.Context, clientSecret, code, verifier, redirectURL string) (oauth2Token, error) {
	if strings.TrimSpace(clientSecret) == "" {
		return oauth2Token{}, ErrOAuth2NotConfigured
	}
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURL)
	form.Set("client_id", p.cfg.ClientID)
	form.Set("client_secret", clientSecret)
	if p.cfg.PKCE {
		form.Set("code_verifier", verifier)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return oauth2Token{}, fmt.Errorf("%w: build request", ErrOAuth2Exchange)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return oauth2Token{}, fmt.Errorf("%w: request failed", ErrOAuth2Exchange)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, oauth2MaxResponseSize))
	if err != nil {
		return oauth2Token{}, fmt.Errorf("%w: read response", ErrOAuth2Exchange)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return oauth2Token{}, fmt.Errorf("%w: status %d", ErrOAuth2Exchange, resp.StatusCode)
	}
	var payload map[string]any
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	if err := dec.Decode(&payload); err != nil {
		return oauth2Token{}, fmt.Errorf("%w: invalid response", ErrOAuth2Exchange)
	}
	accessToken := strVal(payload, "access_token")
	if accessToken == "" {
		return oauth2Token{}, fmt.Errorf("%w: missing access token", ErrOAuth2Exchange)
	}
	return oauth2Token{
		AccessToken: accessToken,
		TokenType:   strVal(payload, "token_type"),
		ExpiresIn:   intVal(payload, "expires_in", 0),
	}, nil
}

func (p *oauth2ProviderAdapter) fetchUser(ctx context.Context, token oauth2Token) (oauth2User, error) {
	raw, status, err := p.fetchJSON(ctx, p.cfg.UserInfoURL, token.AccessToken)
	if err != nil {
		return oauth2User{}, err
	}
	if status < 200 || status >= 300 {
		return oauth2User{}, fmt.Errorf("%w: status %d", ErrOAuth2UserInfo, status)
	}
	if strings.EqualFold(p.cfg.Name, "github") {
		return p.fetchGitHubUser(ctx, raw, token)
	}
	return oauth2UserFromClaims(raw)
}

func (p *oauth2ProviderAdapter) fetchJSON(ctx context.Context, endpoint, accessToken string) (map[string]any, int, error) {
	body, status, err := p.fetchRaw(ctx, endpoint, accessToken)
	if err != nil {
		return nil, status, err
	}
	if status < 200 || status >= 300 {
		return map[string]any{}, status, nil
	}
	var payload map[string]any
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	if err := dec.Decode(&payload); err != nil {
		return nil, status, fmt.Errorf("%w: invalid response", ErrOAuth2UserInfo)
	}
	return payload, status, nil
}

func (p *oauth2ProviderAdapter) fetchJSONArray(ctx context.Context, endpoint, accessToken string) ([]any, int, error) {
	body, status, err := p.fetchRaw(ctx, endpoint, accessToken)
	if err != nil {
		return nil, status, err
	}
	if status < 200 || status >= 300 {
		return nil, status, nil
	}
	var payload []any
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	if err := dec.Decode(&payload); err != nil {
		return nil, status, fmt.Errorf("%w: invalid response", ErrOAuth2UserInfo)
	}
	return payload, status, nil
}

func (p *oauth2ProviderAdapter) fetchRaw(ctx context.Context, endpoint, accessToken string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: build request", ErrOAuth2UserInfo)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: request failed", ErrOAuth2UserInfo)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, oauth2MaxResponseSize))
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("%w: read response", ErrOAuth2UserInfo)
	}
	return body, resp.StatusCode, nil
}
