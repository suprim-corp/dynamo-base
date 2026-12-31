package api

import (
	"net/http/httptest"
	"testing"
)

func TestClientIPUsesForwardedOnlyFromTrustedProxy(t *testing.T) {
	s := &Server{cfg: Config{TrustedProxies: []string{"10.0.0.0/8", "192.0.2.5"}}}

	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "10.1.2.3:4567"
	req.Header.Set("X-Forwarded-For", "198.51.100.7, 10.1.2.4")
	if got := s.clientIP(req); got != "198.51.100.7" {
		t.Fatalf("trusted proxy client IP = %q, want 198.51.100.7", got)
	}

	req = httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "10.1.2.3:4567"
	req.Header.Set("X-Forwarded-For", "198.51.100.7, 192.0.2.5")
	if got := s.clientIP(req); got != "198.51.100.7" {
		t.Fatalf("chained trusted proxy client IP = %q, want 198.51.100.7", got)
	}

	req = httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "203.0.113.9:4567"
	req.Header.Set("X-Forwarded-For", "198.51.100.7")
	if got := s.clientIP(req); got != "203.0.113.9" {
		t.Fatalf("untrusted peer must ignore XFF, got %q", got)
	}

	req = httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "192.0.2.5:4567"
	req.Header.Set("X-Real-IP", "198.51.100.8")
	if got := s.clientIP(req); got != "198.51.100.8" {
		t.Fatalf("trusted proxy X-Real-IP = %q, want 198.51.100.8", got)
	}

	req = httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "10.1.2.3:4567"
	req.Header.Set("X-Forwarded-For", "not-an-ip")
	if got := s.clientIP(req); got != "10.1.2.3" {
		t.Fatalf("invalid XFF should fall back to peer, got %q", got)
	}
}
