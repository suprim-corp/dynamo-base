package api_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/suprim-corp/dynamo-base/internal/api"
)

func newAdminUIServer(t *testing.T) *httptest.Server {
	t.Helper()
	handler := api.New(nil)
	srv := httptest.NewServer(handler)
	t.Cleanup(func() {
		srv.Close()
		handler.Close()
	})
	return srv
}

func doNoRedirect(t *testing.T, srv *httptest.Server, method, path string, headers map[string]string) (*http.Response, string) {
	t.Helper()
	client := srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	req, err := http.NewRequest(method, srv.URL+path, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, string(body)
}

func TestAdminUIRoutesAndHeaders(t *testing.T) {
	srv := newAdminUIServer(t)

	root, _ := doNoRedirect(t, srv, http.MethodGet, "/", nil)
	if root.StatusCode != http.StatusFound {
		t.Fatalf("GET / status = %d, want 302", root.StatusCode)
	}
	if got := root.Header.Get("Location"); got != "/_/" {
		t.Fatalf("GET / Location = %q, want /_/", got)
	}

	slash, _ := doNoRedirect(t, srv, http.MethodGet, "/_", nil)
	if slash.StatusCode != http.StatusMovedPermanently {
		t.Fatalf("GET /_ status = %d, want 301", slash.StatusCode)
	}
	if got := slash.Header.Get("Location"); got != "/_/" {
		t.Fatalf("GET /_ Location = %q, want /_/", got)
	}

	index, body := doNoRedirect(t, srv, http.MethodGet, "/_/", nil)
	if index.StatusCode != http.StatusOK {
		t.Fatalf("GET /_/ status = %d, want 200", index.StatusCode)
	}
	if !strings.Contains(body, `<div id="app"></div>`) {
		t.Fatalf("admin index body = %q", body)
	}
	if got := index.Header.Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("index Cache-Control = %q, want no-cache", got)
	}
	csp := index.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("admin CSP = %q", csp)
	}
	if got := index.Header.Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("X-Frame-Options = %q, want DENY", got)
	}

	fallback, deepBody := doNoRedirect(t, srv, http.MethodGet, "/_/collections", nil)
	if fallback.StatusCode != http.StatusOK || !strings.Contains(deepBody, `<div id="app"></div>`) {
		t.Fatalf("SPA fallback status=%d body=%q", fallback.StatusCode, deepBody)
	}

	match := regexp.MustCompile(`src="(/_/assets/[^"]+\.js)"`).FindStringSubmatch(body)
	if len(match) != 2 {
		t.Fatalf("index HTML has no script asset: %q", body)
	}
	asset, _ := doNoRedirect(t, srv, http.MethodGet, match[1], nil)
	if asset.StatusCode != http.StatusOK {
		t.Fatalf("GET %s status = %d, want 200", match[1], asset.StatusCode)
	}
	if got := asset.Header.Get("Content-Type"); got != "text/javascript; charset=utf-8" {
		t.Fatalf("asset Content-Type = %q", got)
	}
	if got := asset.Header.Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Fatalf("asset Cache-Control = %q", got)
	}
	etag := asset.Header.Get("ETag")
	if etag == "" {
		t.Fatal("asset has no ETag")
	}
	revalidated, _ := doNoRedirect(t, srv, http.MethodGet, match[1], map[string]string{"If-None-Match": etag})
	if revalidated.StatusCode != http.StatusNotModified {
		t.Fatalf("revalidated asset status = %d, want 304", revalidated.StatusCode)
	}

	for _, target := range []string{"/_/assets", "/_/assets/missing.js", "/_/missing.css/"} {
		missing, _ := doNoRedirect(t, srv, http.MethodGet, target, nil)
		if missing.StatusCode != http.StatusNotFound {
			t.Fatalf("GET %s status = %d, want 404", target, missing.StatusCode)
		}
	}
}

func TestAdminUILeavesAPISecurityHeadersStrict(t *testing.T) {
	srv := newAdminUIServer(t)

	health, _ := doNoRedirect(t, srv, http.MethodGet, "/api/health", nil)
	if health.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/health status = %d, want 200", health.StatusCode)
	}
	if got := health.Header.Get("Content-Security-Policy"); !strings.HasPrefix(got, "default-src 'none'") {
		t.Fatalf("API CSP = %q, want strict default-src 'none'", got)
	}
}
