package api_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/suprim-corp/dynamo-base/internal/api"
)

func TestCORSConfigValidation(t *testing.T) {
	tests := []struct {
		name    string
		cfg     api.Config
		wantErr bool
	}{
		{name: "defaults", cfg: api.Config{}},
		{name: "valid normalized", cfg: api.Config{AllowedOrigins: []string{"https://App.Example.com/", "http://localhost:5173"}}},
		{name: "default ports normalized", cfg: api.Config{AllowedOrigins: []string{"https://App.Example.com:443", "http://localhost:80"}}},
		{name: "wildcard", cfg: api.Config{AllowedOrigins: []string{"*"}}},
		{name: "wildcard with credentials", cfg: api.Config{AllowedOrigins: []string{"*"}, AllowCredentials: true}, wantErr: true},
		{name: "bad scheme", cfg: api.Config{AllowedOrigins: []string{"ftp://example.com"}}, wantErr: true},
		{name: "path not allowed", cfg: api.Config{AllowedOrigins: []string{"https://example.com/path"}}, wantErr: true},
		{name: "negative body", cfg: api.Config{MaxBodyBytes: -1}, wantErr: true},
		{name: "negative upload body", cfg: api.Config{MaxUploadBodyBytes: -1}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := api.NormalizeConfig(tt.cfg)
			if (err != nil) != tt.wantErr {
				t.Fatalf("NormalizeConfig error = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && (got.MaxBodyBytes == 0 || got.MaxUploadBodyBytes == 0) {
				t.Fatal("expected default body limits")
			}
		})
	}
}

func TestSecurityHeadersAndCORSAllowedOrigin(t *testing.T) {
	srv, err := api.NewWithConfig(nil, api.Config{AllowedOrigins: []string{"https://app.example.com/"}})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	defer ts.Close()

	req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/health", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "https://app.example.com")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	checks := map[string]string{
		"Access-Control-Allow-Origin": "https://app.example.com",
		"X-Content-Type-Options":      "nosniff",
		"X-Frame-Options":             "DENY",
		"Referrer-Policy":             "no-referrer",
		"Permissions-Policy":          "camera=(), microphone=(), geolocation=()",
		"Content-Security-Policy":     "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'",
		"Cross-Origin-Opener-Policy":  "same-origin-allow-popups",
		"Cache-Control":               "no-store",
	}
	for header, want := range checks {
		if got := resp.Header.Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
	if !strings.Contains(strings.Join(resp.Header.Values("Vary"), ","), "Origin") {
		t.Errorf("Vary = %v, want Origin", resp.Header.Values("Vary"))
	}
}

func TestCORSRejectsUnknownOriginAndAllowsSameOrigin(t *testing.T) {
	srv, err := api.NewWithConfig(nil, api.Config{})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	defer ts.Close()

	req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/health", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "https://evil.example.com")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("unknown origin status = %d, want 403", resp.StatusCode)
	}
	if resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("unknown origin must not receive ACAO")
	}

	req, err = http.NewRequest(http.MethodGet, ts.URL+"/api/health", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", ts.URL)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("same-origin status = %d, want 200", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != ts.URL {
		t.Fatalf("same-origin ACAO = %q, want %q", got, ts.URL)
	}
}

func TestCORSPreflight(t *testing.T) {
	srv, err := api.NewWithConfig(nil, api.Config{AllowedOrigins: []string{"https://app.example.com"}, AllowCredentials: true})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	defer ts.Close()

	req, err := http.NewRequest(http.MethodOptions, ts.URL+"/api/collections/notes/records", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "https://app.example.com")
	req.Header.Set("Access-Control-Request-Method", "POST")
	req.Header.Set("Access-Control-Request-Headers", "authorization, content-type")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("preflight status = %d, body = %s", resp.StatusCode, body)
	}
	checks := map[string]string{
		"Access-Control-Allow-Origin":      "https://app.example.com",
		"Access-Control-Allow-Credentials": "true",
		"Access-Control-Max-Age":           "600",
	}
	for header, want := range checks {
		if got := resp.Header.Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
	for _, want := range []string{"GET", "POST", "PATCH", "DELETE", "OPTIONS"} {
		if !containsHeaderValue(resp.Header.Get("Access-Control-Allow-Methods"), want) {
			t.Errorf("Allow-Methods %q missing %s", resp.Header.Get("Access-Control-Allow-Methods"), want)
		}
	}
	for _, want := range []string{"Authorization", "Content-Type"} {
		if !containsHeaderValue(resp.Header.Get("Access-Control-Allow-Headers"), want) {
			t.Errorf("Allow-Headers %q missing %s", resp.Header.Get("Access-Control-Allow-Headers"), want)
		}
	}

	req, _ = http.NewRequest(http.MethodOptions, ts.URL+"/api/collections/notes/records", nil)
	req.Header.Set("Origin", "https://app.example.com")
	req.Header.Set("Access-Control-Request-Method", "TRACE")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("disallowed method status = %d, want 403", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodOptions, ts.URL+"/api/collections/notes/records", nil)
	req.Header.Set("Origin", "https://app.example.com")
	req.Header.Set("Access-Control-Request-Method", "POST")
	req.Header.Set("Access-Control-Request-Headers", "x-evil")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("disallowed header status = %d, want 403", resp.StatusCode)
	}
}

func TestCORSDefaultPortsAndSameOriginExplicitPort(t *testing.T) {
	srv, err := api.NewWithConfig(nil, api.Config{AllowedOrigins: []string{"https://App.Example.com:443/"}})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	defer ts.Close()

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/health", nil)
	req.Header.Set("Origin", "https://app.example.com")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Access-Control-Allow-Origin") != "https://app.example.com" {
		t.Fatalf("default-port allowlist status = %d ACAO = %q", resp.StatusCode, resp.Header.Get("Access-Control-Allow-Origin"))
	}

	srv, err = api.NewWithConfig(nil, api.Config{})
	if err != nil {
		t.Fatal(err)
	}
	same := httptest.NewServer(srv)
	defer same.Close()
	req, _ = http.NewRequest(http.MethodGet, same.URL+"/api/health", nil)
	req.Host = "app.example.com:80"
	req.Header.Set("Origin", "http://app.example.com")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Access-Control-Allow-Origin") != "http://app.example.com" {
		t.Fatalf("same-origin default port status = %d ACAO = %q", resp.StatusCode, resp.Header.Get("Access-Control-Allow-Origin"))
	}
}

func TestCORSWildcardOpaqueOrigin(t *testing.T) {
	srv, err := api.NewWithConfig(nil, api.Config{AllowedOrigins: []string{"*"}})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	defer ts.Close()
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/health", nil)
	req.Header.Set("Origin", "null")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("wildcard opaque origin status = %d, want 200", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("wildcard opaque ACAO = %q, want *", got)
	}
}

func TestCORSWildcardWithoutCredentials(t *testing.T) {
	srv, err := api.NewWithConfig(nil, api.Config{AllowedOrigins: []string{"*"}})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	defer ts.Close()
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/health", nil)
	req.Header.Set("Origin", "https://any.example.com")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("wildcard ACAO = %q, want *", got)
	}
	if got := resp.Header.Get("Access-Control-Allow-Credentials"); got != "" {
		t.Fatalf("wildcard must not send credentials header, got %q", got)
	}
}

func containsHeaderValue(header, want string) bool {
	for _, part := range strings.Split(header, ",") {
		if strings.EqualFold(strings.TrimSpace(part), want) {
			return true
		}
	}
	return false
}
