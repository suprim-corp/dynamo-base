package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

const logQueueSize = 256
const logDrainTimeout = 3 * time.Second
const logPersistTimeout = 2 * time.Second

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

func (w *statusRecorder) Unwrap() http.ResponseWriter { return w.ResponseWriter }

type requestLogContextKey struct{}

type requestLogState struct {
	mu  sync.Mutex
	err string
}

func (s *requestLogState) setError(value string) {
	s.mu.Lock()
	s.err = value
	s.mu.Unlock()
}

func (s *requestLogState) Error() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

func requestLogStateFromContext(ctx context.Context) *requestLogState {
	state, _ := ctx.Value(requestLogContextKey{}).(*requestLogState)
	return state
}

func (s *Server) requestLogMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		requestID := newRequestID()
		w.Header().Set("X-Request-Id", requestID)
		state := &requestLogState{}
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r.WithContext(context.WithValue(r.Context(), requestLogContextKey{}, state)))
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
		if errText := state.Error(); errText != "" {
			entry["error"] = errText
		}
		attrs := []any{
			"requestId", requestID,
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"durationMs", entry["durationMs"],
		}
		if errText, _ := entry["error"].(string); errText != "" {
			attrs = append(attrs, "error", errText)
		}
		if level == "error" {
			s.cfg.Logger.Error(message, attrs...)
		} else {
			s.cfg.Logger.Info(message, attrs...)
		}
		s.enqueueRequestLog(entry)
	})
}

func (s *Server) enqueueRequestLog(entry map[string]any) {
	s.logMu.RLock()
	defer s.logMu.RUnlock()
	if s.logQueue == nil || s.logStopped {
		return
	}
	select {
	case s.logQueue <- entry:
	default:
		s.cfg.Logger.Warn("request log dropped: queue full", "requestId", entry["requestId"])
	}
}

func (s *Server) runLogWorker() {
	ctx, cancel := context.WithCancel(context.Background())
	s.setLogCancel(cancel)
	defer cancel()
	defer close(s.logDone)
	for {
		select {
		case entry := <-s.logQueue:
			s.persistRequestLog(ctx, entry, logPersistTimeout)
		case <-s.logStop:
			s.logMu.RLock()
			deadline := s.logDrainDeadline
			s.logMu.RUnlock()
			for {
				remaining := time.Until(deadline)
				if remaining <= 0 {
					return
				}
				select {
				case entry := <-s.logQueue:
					timeout := logPersistTimeout
					if remaining < timeout {
						timeout = remaining
					}
					s.persistRequestLog(ctx, entry, timeout)
				default:
					return
				}
			}
		}
	}
}

func (s *Server) persistRequestLog(base context.Context, entry map[string]any, timeout time.Duration) {
	if s.app == nil {
		return
	}
	ctx, cancel := context.WithTimeout(base, timeout)
	defer cancel()
	if err := s.app.RecordLog(ctx, entry); err != nil {
		s.cfg.Logger.Error("failed to persist request log", "requestId", entry["requestId"], "error", err)
	}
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

func sanitizeErrorForLog(err error) string {
	if err == nil {
		return ""
	}
	text := strings.Join(strings.Fields(err.Error()), " ")
	runes := []rune(text)
	if len(runes) > 500 {
		text = string(runes[:500])
	}
	return text
}
