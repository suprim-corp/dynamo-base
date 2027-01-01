// Package api exposes the PocketBase-compatible HTTP API.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/adminui"
	"github.com/suprim-corp/dynamo-base/internal/core"
)

// Server is the HTTP handler for the service.
type Server struct {
	app              *core.App
	mux              *http.ServeMux
	cfg              Config
	handler          http.Handler
	logQueue         chan map[string]any
	logStop          chan struct{}
	logDone          chan struct{}
	logCancel        context.CancelFunc
	logDrainDeadline time.Time
	logMu            sync.RWMutex
	logStopped       bool
	closeOnce        sync.Once
}

// New constructs a Server with default configuration.
func New(app *core.App) *Server {
	s, err := NewWithConfig(app, Config{})
	if err != nil {
		panic(err)
	}
	return s
}

// NewWithConfig constructs a Server with validated CORS and body-limit config.
func NewWithConfig(app *core.App, cfg Config) (*Server, error) {
	normalized, err := NormalizeConfig(cfg)
	if err != nil {
		return nil, err
	}
	if app != nil {
		app.SetHTTPDefaults(normalized.AllowedOrigins, normalized.AllowCredentials, normalized.MaxBodyBytes, normalized.MaxUploadBodyBytes)
	}
	s := &Server{app: app, mux: http.NewServeMux(), cfg: normalized}
	if app != nil {
		s.logQueue = make(chan map[string]any, 256)
		s.logStop = make(chan struct{})
		s.logDone = make(chan struct{})
		go s.runLogWorker()
	}
	s.routes()
	s.handler = s.requestLogMiddleware(securityHeadersMiddleware(s.corsMiddleware(s.bodyLimitMiddleware(s.mux))))
	return s, nil
}

// Close stops the asynchronous request-log worker and drains queued logs.
func (s *Server) Close() {
	if s.logQueue == nil {
		return
	}
	s.closeOnce.Do(func() {
		deadline := time.Now().Add(logDrainTimeout)
		s.logMu.Lock()
		s.logStopped = true
		s.logDrainDeadline = deadline
		close(s.logStop)
		s.logMu.Unlock()
		select {
		case <-s.logDone:
		case <-time.After(logDrainTimeout + 250*time.Millisecond):
			s.cancelLogWorker()
			select {
			case <-s.logDone:
			case <-time.After(250 * time.Millisecond):
			}
		}
		s.cancelLogWorker()
	})
}

func (s *Server) cancelLogWorker() {
	s.logMu.RLock()
	cancel := s.logCancel
	s.logMu.RUnlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Server) setLogCancel(cancel context.CancelFunc) {
	s.logMu.Lock()
	s.logCancel = cancel
	s.logMu.Unlock()
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, adminui.BasePath, http.StatusFound)
	})
	s.mux.HandleFunc("GET /_", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, adminui.BasePath, http.StatusMovedPermanently)
	})
	s.mux.Handle("GET /_/", adminui.Handler())

	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/settings", s.handleSettingsGet)
	s.mux.HandleFunc("PATCH /api/settings", s.handleSettingsUpdate)
	s.mux.HandleFunc("GET /api/logs", s.handleLogsList)
	s.mux.HandleFunc("GET /api/backups", s.handleBackupsGet)

	s.mux.HandleFunc("GET /api/collections", s.handleCollectionsList)
	s.mux.HandleFunc("POST /api/collections", s.handleCollectionCreate)
	s.mux.HandleFunc("GET /api/collections/{collection}", s.handleCollectionView)
	s.mux.HandleFunc("PATCH /api/collections/{collection}", s.handleCollectionUpdate)
	s.mux.HandleFunc("DELETE /api/collections/{collection}", s.handleCollectionDelete)
	s.mux.HandleFunc("DELETE /api/collections/{collection}/truncate", s.handleCollectionTruncate)

	s.mux.HandleFunc("GET /api/collections/{collection}/records", s.handleRecordsList)
	s.mux.HandleFunc("POST /api/collections/{collection}/records", s.handleRecordCreate)
	s.mux.HandleFunc("GET /api/collections/{collection}/records/{id}", s.handleRecordView)
	s.mux.HandleFunc("PATCH /api/collections/{collection}/records/{id}", s.handleRecordUpdate)
	s.mux.HandleFunc("DELETE /api/collections/{collection}/records/{id}", s.handleRecordDelete)

	s.mux.HandleFunc("GET /api/collections/{collection}/auth-methods", s.handleAuthMethods)
	s.mux.HandleFunc("POST /api/collections/{collection}/auth-with-password", s.handleAuthWithPassword)
	s.mux.HandleFunc("POST /api/collections/{collection}/auth-with-oauth2", s.handleAuthWithOAuth2)
	s.mux.HandleFunc("GET /api/oauth2-redirect", s.handleOAuth2Redirect)
	s.mux.HandleFunc("POST /api/oauth2-redirect", s.handleOAuth2Redirect)
	s.mux.HandleFunc("POST /api/collections/{collection}/request-otp", s.handleRequestOTP)
	s.mux.HandleFunc("POST /api/collections/{collection}/auth-with-otp", s.handleAuthWithOTP)
	s.mux.HandleFunc("POST /api/collections/{collection}/auth-with-totp", s.handleAuthWithTOTP)
	s.mux.HandleFunc("POST /api/collections/{collection}/totp-enroll", s.handleTOTPEnroll)
	s.mux.HandleFunc("POST /api/collections/{collection}/totp-confirm", s.handleTOTPConfirm)
	s.mux.HandleFunc("POST /api/collections/{collection}/totp-disable", s.handleTOTPDisable)
	s.mux.HandleFunc("POST /api/collections/{collection}/auth-refresh", s.handleAuthRefresh)
	s.mux.HandleFunc("POST /api/collections/{collection}/request-verification", s.handleRequestVerification)
	s.mux.HandleFunc("POST /api/collections/{collection}/confirm-verification", s.handleConfirmVerification)
	s.mux.HandleFunc("POST /api/collections/{collection}/request-password-reset", s.handleRequestPasswordReset)
	s.mux.HandleFunc("POST /api/collections/{collection}/confirm-password-reset", s.handleConfirmPasswordReset)
	s.mux.HandleFunc("POST /api/collections/{collection}/request-email-change", s.handleRequestEmailChange)
	s.mux.HandleFunc("POST /api/collections/{collection}/confirm-email-change", s.handleConfirmEmailChange)

	s.mux.HandleFunc("POST /api/batch", s.handleBatch)

	s.mux.HandleFunc("GET /api/realtime", s.handleRealtimeConnect)
	s.mux.HandleFunc("POST /api/realtime", s.handleRealtimeSubscribe)

	s.mux.HandleFunc("POST /api/files/token", s.handleFileToken)
	s.mux.HandleFunc("GET /api/files/{collection}/{recordId}/{filename}", s.handleFileDownload)
}

type apiError struct {
	Status  int    `json:"status"`
	Message string `json:"message"`
	Data    any    `json:"data"`
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	if w.Header().Get("Cache-Control") == "" {
		w.Header().Set("Cache-Control", "no-store")
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, message string, data any) {
	writeJSON(w, status, newAPIError(status, message, data))
}

func fieldError(message string) map[string]any {
	return map[string]any{"code": "validation_invalid", "message": message}
}

func decodeBody(r *http.Request) (map[string]any, error) {
	dec := json.NewDecoder(r.Body)
	dec.UseNumber()
	var body map[string]any
	if err := dec.Decode(&body); err != nil {
		if errors.Is(err, io.EOF) {
			return map[string]any{}, nil
		}
		return nil, err
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, errors.New("request body must contain a single JSON object")
		}
		return nil, err
	}
	if body == nil {
		body = map[string]any{}
	}
	return body, nil
}

// actor resolves the Authorization header into an Actor (nil when guest).
func (s *Server) actor(r *http.Request) *core.Actor {
	token := authTokenFromRequest(r)
	if token == "" {
		return nil
	}
	actor, err := s.app.Authenticate(r.Context(), token)
	if err != nil {
		return nil
	}
	return actor
}

func authTokenFromRequest(r *http.Request) string {
	token := r.Header.Get("Authorization")
	if len(token) > 7 && strings.EqualFold(token[:7], "Bearer ") {
		return token[7:]
	}
	return token
}

func (s *Server) requireSuperuser(w http.ResponseWriter, r *http.Request) (*core.Actor, bool) {
	actor := s.actor(r)
	if actor.IsSuper() {
		return actor, true
	}
	writeError(w, http.StatusForbidden, "Only superusers can access this resource.", nil)
	return nil, false
}

// loadCollection resolves the {collection} path value by id or name.
func (s *Server) loadCollection(w http.ResponseWriter, r *http.Request) (map[string]any, bool) {
	col, err := s.app.GetCollection(r.Context(), r.PathValue("collection"))
	if err != nil {
		if errors.Is(err, core.ErrNotFound) {
			writeError(w, http.StatusNotFound, "Missing collection context.", nil)
			return nil, false
		}
		s.handleError(w, r, err, "")
		return nil, false
	}
	return col, true
}

func writeDecodeError(w http.ResponseWriter, err error, badRequestMessage string) {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		writeError(w, http.StatusRequestEntityTooLarge, "Request body is too large.", nil)
		return
	}
	writeError(w, http.StatusBadRequest, badRequestMessage, nil)
}
