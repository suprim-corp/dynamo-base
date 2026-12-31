package api_test

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"crypto/sha256"
)

const (
	mockOAuth2ClientID     = "mock-client"
	mockOAuth2ClientSecret = "mock-secret"
	mockOAuth2AccessToken  = "mock-access"
)

type mockOAuth2Code struct {
	Challenge   string
	RedirectURI string
	ClientID    string
}

type mockOAuth2Provider struct {
	t      *testing.T
	server *httptest.Server
	mu     sync.Mutex
	seq    int
	codes  map[string]mockOAuth2Code

	userInfo     string
	googleInfo   string
	githubInfo   string
	githubEmails string
	failToken    bool
	tokenCalls   int
}

func newMockOAuth2Provider(t *testing.T) *mockOAuth2Provider {
	t.Helper()
	m := &mockOAuth2Provider{
		t:            t,
		codes:        map[string]mockOAuth2Code{},
		userInfo:     `{"sub":"mock-subject-1","name":"Mock User","preferred_username":"mockuser","picture":"https://example.com/avatar.png","email":"mock@example.com","email_verified":true}`,
		googleInfo:   `{"sub":"google-subject-1","name":"Google User","picture":"https://example.com/google.png","email":"google@example.com","email_verified":true}`,
		githubInfo:   `{"id":12345,"login":"octocat","name":"GitHub User","avatar_url":"https://example.com/github.png"}`,
		githubEmails: `[{"email":"other@example.com","primary":false,"verified":true},{"email":"github@example.com","primary":true,"verified":true}]`,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /oauth/authorize", m.handleAuthorize)
	mux.HandleFunc("POST /oauth/token", m.handleToken)
	mux.HandleFunc("GET /oauth/userinfo", m.handleUserInfo)
	mux.HandleFunc("GET /google/userinfo", m.handleGoogleUserInfo)
	mux.HandleFunc("GET /github/user", m.handleGitHubUser)
	mux.HandleFunc("GET /github/user/emails", m.handleGitHubEmails)
	m.server = httptest.NewServer(mux)
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockOAuth2Provider) URL() string { return m.server.URL }

func (m *mockOAuth2Provider) setUserInfo(raw string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.userInfo = raw
}

func (m *mockOAuth2Provider) setFailToken(fail bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failToken = fail
}

func (m *mockOAuth2Provider) issueCode(challenge, redirectURI, clientID string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.seq++
	code := fmt.Sprintf("mock-code-%d", m.seq)
	m.codes[code] = mockOAuth2Code{Challenge: challenge, RedirectURI: redirectURI, ClientID: clientID}
	return code
}

func (m *mockOAuth2Provider) handleAuthorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	redirectURI := q.Get("redirect_uri")
	if redirectURI == "" {
		http.Error(w, "missing redirect_uri", http.StatusBadRequest)
		return
	}
	code := m.issueCode(q.Get("code_challenge"), redirectURI, q.Get("client_id"))
	target, err := url.Parse(redirectURI)
	if err != nil {
		http.Error(w, "invalid redirect_uri", http.StatusBadRequest)
		return
	}
	targetQuery := target.Query()
	targetQuery.Set("code", code)
	targetQuery.Set("state", q.Get("state"))
	target.RawQuery = targetQuery.Encode()
	http.Redirect(w, r, target.String(), http.StatusFound)
}

func (m *mockOAuth2Provider) handleToken(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	m.tokenCalls++
	fail := m.failToken
	m.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if fail {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"mock failure"}`))
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	code := r.PostFormValue("code")
	m.mu.Lock()
	stored, ok := m.codes[code]
	if ok {
		delete(m.codes, code)
	}
	m.mu.Unlock()
	if !ok || r.PostFormValue("client_id") != stored.ClientID ||
		r.PostFormValue("client_secret") != mockOAuth2ClientSecret ||
		r.PostFormValue("redirect_uri") != stored.RedirectURI {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
		return
	}
	if stored.Challenge != "" {
		sum := sha256.Sum256([]byte(r.PostFormValue("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(sum[:]) != stored.Challenge {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"pkce failed"}`))
			return
		}
	}
	_, _ = w.Write([]byte(`{"access_token":"` + mockOAuth2AccessToken + `","token_type":"Bearer","expires_in":3600}`))
}

func (m *mockOAuth2Provider) requireBearer(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("Authorization") != "Bearer "+mockOAuth2AccessToken {
		http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
		return false
	}
	return true
}

func (m *mockOAuth2Provider) handleUserInfo(w http.ResponseWriter, r *http.Request) {
	if !m.requireBearer(w, r) {
		return
	}
	m.mu.Lock()
	raw := m.userInfo
	m.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(raw))
}

func (m *mockOAuth2Provider) handleGoogleUserInfo(w http.ResponseWriter, r *http.Request) {
	if !m.requireBearer(w, r) {
		return
	}
	m.mu.Lock()
	raw := m.googleInfo
	m.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(raw))
}

func (m *mockOAuth2Provider) handleGitHubUser(w http.ResponseWriter, r *http.Request) {
	if !m.requireBearer(w, r) {
		return
	}
	m.mu.Lock()
	raw := m.githubInfo
	m.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(raw))
}

func (m *mockOAuth2Provider) handleGitHubEmails(w http.ResponseWriter, r *http.Request) {
	if !m.requireBearer(w, r) {
		return
	}
	m.mu.Lock()
	raw := m.githubEmails
	m.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(raw))
}

func mockProviderConfig(m *mockOAuth2Provider, name, userInfoPath string) map[string]any {
	base := strings.TrimRight(m.URL(), "/")
	return map[string]any{
		"name":            name,
		"clientId":        mockOAuth2ClientID,
		"clientSecretEnv": "MOCK_OAUTH2_CLIENT_SECRET",
		"authURL":         base + "/oauth/authorize",
		"tokenURL":        base + "/oauth/token",
		"userInfoURL":     base + userInfoPath,
		"scopes":          []any{"openid", "email", "profile"},
	}
}

func (m *mockOAuth2Provider) tokenRequestCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.tokenCalls
}

func (m *mockOAuth2Provider) mustJSON(raw string) map[string]any {
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		m.t.Fatalf("invalid mock JSON: %v", err)
	}
	return out
}
