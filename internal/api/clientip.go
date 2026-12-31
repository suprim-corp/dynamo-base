package api

import (
	"net"
	"net/http"
	"strings"
)

func requestIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

// clientIP returns the direct peer IP unless that peer is a configured trusted
// proxy, in which case it walks X-Forwarded-For from right to left. Invalid
// forwarded addresses fall back to the direct peer instead of trusting them.
func (s *Server) clientIP(r *http.Request) string {
	peer := requestIP(r)
	if len(s.cfg.TrustedProxies) == 0 || !trustedProxy(peer, s.cfg.TrustedProxies) {
		return peer
	}
	raw := strings.TrimSpace(r.Header.Get("X-Forwarded-For"))
	if raw == "" {
		raw = strings.TrimSpace(r.Header.Get("X-Real-IP"))
	}
	if raw == "" {
		return peer
	}
	parts := strings.Split(raw, ",")
	addrs := make([]string, 0, len(parts))
	for _, part := range parts {
		ip := net.ParseIP(strings.TrimSpace(part))
		if ip == nil {
			return peer
		}
		addrs = append(addrs, ip.String())
	}
	for i := len(addrs) - 1; i >= 0; i-- {
		if !trustedProxy(addrs[i], s.cfg.TrustedProxies) {
			return addrs[i]
		}
	}
	return addrs[0]
}

func trustedProxy(ipStr string, proxies []string) bool {
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return false
	}
	for _, proxy := range proxies {
		if strings.Contains(proxy, "/") {
			_, network, err := net.ParseCIDR(proxy)
			if err == nil && network.Contains(ip) {
				return true
			}
			continue
		}
		if candidate := net.ParseIP(proxy); candidate != nil && candidate.Equal(ip) {
			return true
		}
	}
	return false
}
