package api

import (
	"bytes"
	"context"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/suprim-corp/dynamo-base/internal/core"
)

var (
	corsAllowedMethods = []string{
		http.MethodGet,
		http.MethodHead,
		http.MethodPost,
		http.MethodPatch,
		http.MethodDelete,
		http.MethodOptions,
	}
	corsAllowedHeaders = []string{
		"Accept",
		"Authorization",
		"Cache-Control",
		"Content-Type",
		"Pragma",
		"Range",
		"X-Requested-With",
	}
)

func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		h.Set("Cross-Origin-Opener-Policy", "same-origin-allow-popups")
		if r.TLS != nil {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) runtimeHTTPConfig(ctx context.Context) Config {
	cfg := s.cfg
	if s.app == nil {
		return cfg
	}
	settings, err := s.app.GetSettings(ctx)
	if err != nil {
		return cfg
	}
	cfg.AllowedOrigins = settings.CORS.AllowedOrigins
	cfg.AllowCredentials = settings.CORS.AllowCredentials
	cfg.MaxBodyBytes = settings.Limits.MaxBodyBytes
	cfg.MaxUploadBodyBytes = settings.Limits.MaxUploadBodyBytes
	return cfg
}

func (s *Server) bodyLimitMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body == nil {
			next.ServeHTTP(w, r)
			return
		}
		cfg := s.runtimeHTTPConfig(r.Context())
		limit := cfg.MaxBodyBytes
		multipartUpload := isRecordUploadRequest(r)
		if multipartUpload {
			limit = cfg.MaxUploadBodyBytes
		}
		if isBatchRequest(r) {
			limit = s.batchBodyLimit(r.Context())
			multipartUpload = true
		}
		if r.ContentLength > limit {
			writeError(w, http.StatusRequestEntityTooLarge, "Request body is too large.", nil)
			return
		}
		if r.ContentLength < 0 {
			if multipartUpload {
				r.Body = http.MaxBytesReader(w, r.Body, limit)
				next.ServeHTTP(w, r)
				return
			}
			readLimit := limit
			if readLimit < 1<<62 {
				readLimit++
			}
			data, err := io.ReadAll(io.LimitReader(r.Body, readLimit))
			_ = r.Body.Close()
			if err != nil {
				writeError(w, http.StatusBadRequest, "Failed to read request body.", nil)
				return
			}
			if int64(len(data)) > limit {
				writeError(w, http.StatusRequestEntityTooLarge, "Request body is too large.", nil)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(data))
		} else {
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		next.ServeHTTP(w, r)
	})
}

func isBatchRequest(r *http.Request) bool {
	return r.Method == http.MethodPost && r.URL.Path == "/api/batch"
}

// batchBodyLimit returns the batch settings body limit, falling back to the
// default when settings cannot be read.
func (s *Server) batchBodyLimit(ctx context.Context) int64 {
	if s.app != nil {
		if settings, err := s.app.GetSettings(ctx); err == nil {
			return settings.Batch.MaxBodySize
		}
	}
	return core.DefaultBatchMaxBodySize
}

func isRecordUploadRequest(r *http.Request) bool {
	if r.Method != http.MethodPost && r.Method != http.MethodPatch {
		return false
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || !strings.EqualFold(mediaType, "multipart/form-data") {
		return false
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) < 4 || parts[0] != "api" || parts[1] != "collections" || parts[3] != "records" {
		return false
	}
	return len(parts) == 4 || len(parts) == 5
}

func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := s.runtimeHTTPConfig(r.Context())
		addVary(w.Header(), "Origin")
		origin := r.Header.Get("Origin")
		if origin == "" {
			next.ServeHTTP(w, r)
			return
		}
		wildcard := cfg.hasWildcard() && !cfg.AllowCredentials
		normalized, err := normalizeOrigin(origin)
		if !wildcard && (err != nil || !(sameOrigin(r, normalized) || cfg.originAllowed(normalized))) {
			writeError(w, http.StatusForbidden, "Origin is not allowed.", nil)
			return
		}

		if wildcard {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		} else {
			w.Header().Set("Access-Control-Allow-Origin", origin)
		}
		if cfg.AllowCredentials {
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		w.Header().Set("Access-Control-Expose-Headers", "Content-Disposition, ETag")

		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			handlePreflight(w, r, cfg)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func handlePreflight(w http.ResponseWriter, r *http.Request, cfg Config) {
	h := w.Header()
	addVary(h, "Access-Control-Request-Method")
	addVary(h, "Access-Control-Request-Headers")

	method := strings.ToUpper(strings.TrimSpace(r.Header.Get("Access-Control-Request-Method")))
	if !containsFold(corsAllowedMethods, method) {
		writeError(w, http.StatusForbidden, "CORS method is not allowed.", nil)
		return
	}
	for _, raw := range strings.Split(r.Header.Get("Access-Control-Request-Headers"), ",") {
		header := strings.TrimSpace(raw)
		if header != "" && !containsFold(corsAllowedHeaders, header) {
			writeError(w, http.StatusForbidden, "CORS header is not allowed.", nil)
			return
		}
	}

	h.Set("Access-Control-Allow-Methods", strings.Join(corsAllowedMethods, ", "))
	h.Set("Access-Control-Allow-Headers", strings.Join(corsAllowedHeaders, ", "))
	h.Set("Access-Control-Max-Age", "600")
	if cfg.AllowCredentials {
		h.Set("Access-Control-Allow-Credentials", "true")
	}
	w.WriteHeader(http.StatusNoContent)
}

func sameOrigin(r *http.Request, origin string) bool {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	requestOrigin, err := normalizeOrigin(scheme + "://" + r.Host)
	return err == nil && origin == requestOrigin
}

func addVary(h http.Header, value string) {
	for _, existing := range h.Values("Vary") {
		for _, item := range strings.Split(existing, ",") {
			if strings.EqualFold(strings.TrimSpace(item), value) {
				return
			}
		}
	}
	h.Add("Vary", value)
}

func containsFold(values []string, target string) bool {
	for _, value := range values {
		if strings.EqualFold(value, target) {
			return true
		}
	}
	return false
}
