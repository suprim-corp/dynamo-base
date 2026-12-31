package adminui_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/suprim-corp/dynamo-base/internal/adminui"
)

func testHandler(t *testing.T) http.Handler {
	t.Helper()
	h, err := adminui.New(fstest.MapFS{
		"index.html":         {Data: []byte(`<!doctype html><div id="app"></div><script type="module" src="/_/assets/app-abc.js"></script>`)},
		"assets/app-abc.js":  {Data: []byte("console.log('admin')")},
		"assets/app-abc.css": {Data: []byte("body{color:red}")},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return h
}

func request(t *testing.T, h http.Handler, method, target string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestServesIndexAndAssets(t *testing.T) {
	h := testHandler(t)

	index := request(t, h, http.MethodGet, "/_/", nil)
	if index.Code != http.StatusOK {
		t.Fatalf("GET /_/ status = %d, want 200", index.Code)
	}
	if !strings.Contains(index.Body.String(), `<div id="app"></div>`) {
		t.Fatalf("index body = %q", index.Body.String())
	}
	if got := index.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Fatalf("index content type = %q", got)
	}
	if got := index.Header().Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("index cache control = %q, want no-cache", got)
	}
	if got := index.Header().Get("Content-Security-Policy"); got != adminui.ContentSecurityPolicy {
		t.Fatalf("index CSP = %q", got)
	}
	if !strings.Contains(index.Header().Get("Content-Security-Policy"), "script-src 'self'") {
		t.Fatalf("index CSP does not allow same-origin scripts: %q", index.Header().Get("Content-Security-Policy"))
	}
	if index.Header().Get("ETag") == "" {
		t.Fatal("index is missing ETag")
	}

	asset := request(t, h, http.MethodGet, "/_/assets/app-abc.js", nil)
	if asset.Code != http.StatusOK {
		t.Fatalf("asset status = %d, want 200", asset.Code)
	}
	if got := asset.Header().Get("Content-Type"); got != "text/javascript; charset=utf-8" {
		t.Fatalf("asset content type = %q", got)
	}
	if got := asset.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Fatalf("asset cache control = %q", got)
	}
}

func TestServesSPAFallbackForClientRoutes(t *testing.T) {
	h := testHandler(t)
	for _, target := range []string{"/_/collections", "/_/collections/posts/records", "/_/collections/"} {
		rec := request(t, h, http.MethodGet, target, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", target, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), `<div id="app"></div>`) {
			t.Fatalf("GET %s did not return the SPA shell", target)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
			t.Fatalf("GET %s cache control = %q, want no-cache", target, got)
		}
	}
}

func TestMissingAssetsAndTraversalReturnNotFound(t *testing.T) {
	h := testHandler(t)
	cases := []string{
		"/_/assets",
		"/_/assets/missing.js",
		"/_/assets/",
		"/_/assets/../index.html",
		"/_/missing.css",
		"/_/missing.css/",
	}
	for _, target := range cases {
		rec := request(t, h, http.MethodGet, target, nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET %s status = %d, want 404", target, rec.Code)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/_/", nil)
	req.URL.Path = "/_/assets/../index.html"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("traversal status = %d, want 404", rec.Code)
	}
}

func TestRevalidatesWithETag(t *testing.T) {
	h := testHandler(t)
	first := request(t, h, http.MethodGet, "/_/", nil)
	etag := first.Header().Get("ETag")

	second := request(t, h, http.MethodGet, "/_/", map[string]string{"If-None-Match": etag})
	if second.Code != http.StatusNotModified {
		t.Fatalf("conditional GET status = %d, want 304", second.Code)
	}
	body, _ := io.ReadAll(second.Body)
	if len(body) != 0 {
		t.Fatalf("304 body = %q, want empty", body)
	}
}

func TestHeadAndMethodRestrictions(t *testing.T) {
	h := testHandler(t)

	head := request(t, h, http.MethodHead, "/_/", nil)
	if head.Code != http.StatusOK {
		t.Fatalf("HEAD status = %d, want 200", head.Code)
	}
	if head.Body.Len() != 0 {
		t.Fatalf("HEAD body length = %d, want 0", head.Body.Len())
	}

	post := request(t, h, http.MethodPost, "/_/", nil)
	if post.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, want 405", post.Code)
	}
	if got := post.Header().Get("Allow"); got != "GET, HEAD" {
		t.Fatalf("Allow header = %q", got)
	}
}

func TestEmbeddedHandlerServesBuiltBundle(t *testing.T) {
	rec := request(t, adminui.Handler(), http.MethodGet, "/_/", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("embedded index status = %d, want 200", rec.Code)
	}
	html := rec.Body.String()
	if !strings.Contains(html, `<div id="app"></div>`) {
		t.Fatal("embedded index.html does not contain the app mount node")
	}

	match := regexp.MustCompile(`src="(/_/assets/[^"]+\.js)"`).FindStringSubmatch(html)
	if len(match) != 2 {
		t.Fatalf("embedded index.html has no hashed script asset: %q", html)
	}
	asset := request(t, adminui.Handler(), http.MethodGet, match[1], nil)
	if asset.Code != http.StatusOK {
		t.Fatalf("embedded asset %s status = %d, want 200", match[1], asset.Code)
	}
	if asset.Body.Len() == 0 {
		t.Fatalf("embedded asset %s is empty", match[1])
	}
}

func TestNewRejectsMissingIndex(t *testing.T) {
	if _, err := adminui.New(fstest.MapFS{"assets/app.js": {Data: []byte("x")}}); err == nil {
		t.Fatal("New succeeded without index.html")
	}
}
