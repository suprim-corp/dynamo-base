package api

import (
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"strings"
)

// DefaultMaxBodyBytes is the default maximum JSON request body size (4 MiB).
const DefaultMaxBodyBytes int64 = 4 << 20

// DefaultMaxUploadBodyBytes is the default maximum multipart upload body size.
const DefaultMaxUploadBodyBytes int64 = 64 << 20

// Config controls CORS, request body limits and HTTP defaults.
type Config struct {
	// AllowedOrigins lists cross-origin origins allowed to call the API.
	// An entry of "*" allows any origin when AllowCredentials is false.
	AllowedOrigins []string
	// AllowCredentials sends Access-Control-Allow-Credentials for exact
	// origin allowlist entries. It cannot be combined with "*".
	AllowCredentials bool
	// MaxBodyBytes limits JSON request body reads. Zero uses DefaultMaxBodyBytes.
	MaxBodyBytes int64
	// MaxUploadBodyBytes limits multipart record upload bodies. Zero uses
	// DefaultMaxUploadBodyBytes.
	MaxUploadBodyBytes int64
	// TrustedProxies lists IP addresses or CIDR ranges whose X-Forwarded-For
	// and X-Real-IP headers are honoured for client IP resolution.
	TrustedProxies []string
	// Logger receives structured request logs. Nil discards them.
	Logger *slog.Logger
}

// NormalizeConfig validates and normalizes API configuration.
func NormalizeConfig(cfg Config) (Config, error) {
	if cfg.MaxBodyBytes == 0 {
		cfg.MaxBodyBytes = DefaultMaxBodyBytes
	}
	if cfg.MaxBodyBytes < 0 {
		return Config{}, fmt.Errorf("max body bytes must be positive")
	}
	if cfg.MaxUploadBodyBytes == 0 {
		cfg.MaxUploadBodyBytes = DefaultMaxUploadBodyBytes
	}
	if cfg.MaxUploadBodyBytes < 0 {
		return Config{}, fmt.Errorf("max upload body bytes must be positive")
	}
	origins := make([]string, 0, len(cfg.AllowedOrigins))
	seen := map[string]bool{}
	for _, raw := range cfg.AllowedOrigins {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		origin := raw
		if origin == "*" {
			if cfg.AllowCredentials {
				return Config{}, fmt.Errorf("wildcard CORS origin cannot be combined with credentials")
			}
			if !seen[origin] {
				seen[origin] = true
				origins = append(origins, origin)
			}
			continue
		}
		normalized, err := normalizeOrigin(origin)
		if err != nil {
			return Config{}, fmt.Errorf("invalid CORS origin %q: %w", raw, err)
		}
		if !seen[normalized] {
			seen[normalized] = true
			origins = append(origins, normalized)
		}
	}
	cfg.AllowedOrigins = origins
	proxies := make([]string, 0, len(cfg.TrustedProxies))
	seenProxies := map[string]bool{}
	for _, raw := range cfg.TrustedProxies {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		normalized, err := normalizeProxy(raw)
		if err != nil {
			return Config{}, err
		}
		if !seenProxies[normalized] {
			seenProxies[normalized] = true
			proxies = append(proxies, normalized)
		}
	}
	cfg.TrustedProxies = proxies
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.NewJSONHandler(io.Discard, nil))
	}
	return cfg, nil
}

func normalizeProxy(raw string) (string, error) {
	if strings.Contains(raw, "/") {
		_, network, err := net.ParseCIDR(raw)
		if err != nil {
			return "", fmt.Errorf("invalid trusted proxy %q: %w", raw, err)
		}
		return network.String(), nil
	}
	ip := net.ParseIP(raw)
	if ip == nil {
		return "", fmt.Errorf("invalid trusted proxy %q", raw)
	}
	return ip.String(), nil
}

func normalizeOrigin(raw string) (string, error) {
	raw = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "/"))
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("scheme must be http or https")
	}
	if u.Host == "" || strings.HasSuffix(u.Host, ":") || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("origin must be scheme://host[:port]")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", fmt.Errorf("origin must include a host")
	}
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port != "" {
		host += ":" + port
	}
	return scheme + "://" + host, nil
}

func (cfg Config) originAllowed(origin string) bool {
	for _, allowed := range cfg.AllowedOrigins {
		if allowed == "*" || allowed == origin {
			return true
		}
	}
	return false
}

func (cfg Config) hasWildcard() bool {
	for _, allowed := range cfg.AllowedOrigins {
		if allowed == "*" {
			return true
		}
	}
	return false
}
