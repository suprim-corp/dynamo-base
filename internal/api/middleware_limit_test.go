package api_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/suprim-corp/dynamo-base/internal/api"
)

func TestBodyLimitReturns413(t *testing.T) {
	srv, err := api.NewWithConfig(nil, api.Config{MaxBodyBytes: 64})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	defer ts.Close()

	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/realtime", strings.NewReader(`{"clientId":"`+strings.Repeat("a", 100)+`"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("content-length limit status = %d, want 413", resp.StatusCode)
	}
	if out["status"] != float64(http.StatusRequestEntityTooLarge) {
		t.Fatalf("413 body = %v", out)
	}

	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/realtime", strings.NewReader(`{"clientId":"x"}`+strings.Repeat(" ", 500)))
	req.Header.Set("Content-Type", "application/json")
	req.ContentLength = -1
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("chunked trailing padding status = %d, want 413", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/api/health", strings.NewReader(strings.Repeat("x", 500)))
	req.ContentLength = -1
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("chunked GET body status = %d, want 413", resp.StatusCode)
	}
}

func TestDecodeBodyRejectsTrailingJSON(t *testing.T) {
	srv, err := api.NewWithConfig(nil, api.Config{})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	defer ts.Close()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/realtime", strings.NewReader(`{"clientId":"x"}{"clientId":"y"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("trailing JSON status = %d, want 400", resp.StatusCode)
	}
}

func TestCORSAuthRequestAndSSE(t *testing.T) {
	env := newEnvWithConfig(t, api.Config{AllowedOrigins: []string{"https://app.example.com"}})
	token := env.loginSuperuser()

	req, _ := http.NewRequest(http.MethodGet, env.base+"/api/collections", nil)
	req.Header.Set("Origin", "https://app.example.com")
	req.Header.Set("Authorization", token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cross-origin auth request status = %d, want 200", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "https://app.example.com" {
		t.Fatalf("auth ACAO = %q", got)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ = http.NewRequestWithContext(ctx, http.MethodGet, env.base+"/api/realtime", nil)
	req.Header.Set("Origin", "https://app.example.com")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		t.Fatalf("SSE status = %d, want 200", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "https://app.example.com" {
		t.Fatalf("SSE ACAO = %q", got)
	}
	if got := resp.Header.Get("Content-Type"); got != "text/event-stream" {
		t.Fatalf("SSE content-type = %q", got)
	}
	scanner := bufio.NewScanner(resp.Body)
	found := false
	for scanner.Scan() {
		if strings.Contains(scanner.Text(), "PB_CONNECT") {
			found = true
			break
		}
	}
	resp.Body.Close()
	cancel()
	if !found {
		t.Fatal("SSE response did not emit PB_CONNECT")
	}
}
