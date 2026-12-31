package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type statusRecorder struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (w *statusRecorder) WriteHeader(status int) {
	if w.wrote {
		return
	}
	w.wrote = true
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusRecorder) Write(data []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(data)
}

func (w *statusRecorder) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *statusRecorder) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (s *Server) requestLogMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		requestID := newRequestID()
		w.Header().Set("X-Request-Id", requestID)
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		elapsed := time.Since(start)
		if skipRequestLog(r.URL.Path) {
			return
		}
		level := "info"
		message := "request completed"
		if rec.status >= 500 {
			level = "error"
			message = "request failed"
		}
		entry := map[string]any{
			"level":      level,
			"message":    message,
			"method":     r.Method,
			"path":       r.URL.Path,
			"status":     rec.status,
			"durationMs": float64(elapsed.Microseconds()) / 1000,
			"requestId":  requestID,
			"clientIp":   s.clientIP(r),
		}
		attrs := []any{
			"requestId", requestID,
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"durationMs", entry["durationMs"],
		}
		if level == "error" {
			s.cfg.Logger.Error(message, attrs...)
		} else {
			s.cfg.Logger.Info(message, attrs...)
		}
		if s.app != nil {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*time.Second)
			if err := s.app.RecordLog(ctx, entry); err != nil {
				s.cfg.Logger.Error("failed to persist request log", "requestId", requestID, "error", err)
			}
			cancel()
		}
	})
}

func skipRequestLog(path string) bool {
	return path == "/api/health" || path == "/api/logs" || strings.HasPrefix(path, "/api/logs/")
}

func newRequestID() string {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("req%d", time.Now().UnixNano())
	}
	return "req_" + hex.EncodeToString(buf[:])
}
