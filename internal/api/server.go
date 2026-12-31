// Package api exposes the PocketBase-compatible HTTP API.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/adminui"
	"github.com/suprim-corp/dynamo-base/internal/blobstore"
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
	if data == nil {
		data = map[string]any{}
	}
	writeJSON(w, status, apiError{Status: status, Message: message, Data: data})
}

func fieldError(message string) map[string]any {
	return map[string]any{"code": "validation_invalid", "message": message}
}

// handleError maps core errors to PocketBase-style HTTP errors.
func (s *Server) handleError(w http.ResponseWriter, r *http.Request, err error, badRequestMessage string) {
	var verr *core.ValidationError
	if errors.As(err, &verr) {
		data := make(map[string]any, len(verr.Fields))
		for field, msg := range verr.Fields {
			data[field] = fieldError(msg)
		}
		msg := badRequestMessage
		if msg == "" {
			msg = "An error occurred while validating the submitted data."
		}
		writeError(w, http.StatusBadRequest, msg, data)
		return
	}

	var fe *core.ForbiddenError
	if errors.As(err, &fe) {
		writeError(w, http.StatusForbidden, fe.Message, nil)
		return
	}

	var rl *core.RateLimitError
	if errors.As(err, &rl) {
		seconds := int(math.Ceil(rl.RetryAfter.Seconds()))
		if seconds < 1 {
			seconds = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeError(w, http.StatusTooManyRequests, "Too many requests.", nil)
		return
	}

	switch {
	case errors.Is(err, core.ErrInvalidOTP):
		writeError(w, http.StatusBadRequest, "Invalid or expired OTP.", nil)
	case errors.Is(err, core.ErrInvalidTOTP):
		writeError(w, http.StatusBadRequest, "Invalid TOTP code.", nil)
	case errors.Is(err, core.ErrInvalidMFA):
		writeError(w, http.StatusBadRequest, "Invalid or expired MFA session.", nil)
	case errors.Is(err, core.ErrMFADifferentMethod):
		writeError(w, http.StatusBadRequest, "A different authentication method is required.", nil)
	case errors.Is(err, core.ErrTOTPNotConfigured):
		writeError(w, http.StatusServiceUnavailable, "TOTP is not configured.", nil)
	case errors.Is(err, core.ErrOTPNotConfigured):
		writeError(w, http.StatusServiceUnavailable, "OTP is not configured.", nil)
	case errors.Is(err, core.ErrOAuth2NotConfigured):
		writeError(w, http.StatusServiceUnavailable, "OAuth2 authentication is not configured.", nil)
	case errors.Is(err, core.ErrOAuth2Exchange):
		writeError(w, http.StatusBadRequest, "Failed to fetch OAuth2 token.", nil)
	case errors.Is(err, core.ErrOAuth2UserInfo):
		writeError(w, http.StatusBadRequest, "Failed to fetch OAuth2 user.", nil)
	case errors.Is(err, core.ErrOAuth2State):
		writeError(w, http.StatusBadRequest, "Invalid or expired OAuth2 state.", nil)
	case errors.Is(err, core.ErrOAuth2EmailRequired):
		writeError(w, http.StatusBadRequest, "The OAuth2 provider did not return a verified email.", nil)
	case errors.Is(err, core.ErrOAuth2AccountConflict):
		writeError(w, http.StatusBadRequest, "Failed to authenticate.", nil)
	case errors.Is(err, core.ErrInvalidToken):
		writeError(w, http.StatusBadRequest, "Failed to verify token.", map[string]any{
			"token": map[string]any{
				"code":    "validation_invalid_token",
				"message": "Invalid or expired token.",
			},
		})
	case errors.Is(err, core.ErrMailNotConfigured):
		writeError(w, http.StatusServiceUnavailable, "Mail delivery is not configured.", nil)
	case errors.Is(err, core.ErrMailDelivery):
		writeError(w, http.StatusBadGateway, "Failed to send email.", nil)
	case errors.Is(err, blobstore.ErrNotConfigured):
		writeError(w, http.StatusServiceUnavailable, "File storage is not configured.", nil)
	case errors.Is(err, blobstore.ErrNotFound):
		writeError(w, http.StatusNotFound, "The requested resource wasn't found.", nil)
	case errors.Is(err, core.ErrForbidden):
		writeError(w, http.StatusForbidden, "Only superusers can perform this action.", nil)
	case errors.Is(err, core.ErrRecordModified):
		writeError(w, http.StatusConflict, "The record was modified concurrently. Retry the request.", nil)
	case errors.Is(err, core.ErrConflict):
		writeError(w, http.StatusConflict, "The resource was modified concurrently. Retry the request.", nil)
	case errors.Is(err, core.ErrNotFound):
		writeError(w, http.StatusNotFound, "The requested resource wasn't found.", nil)
	case errors.Is(err, core.ErrAuth):
		writeError(w, http.StatusBadRequest, "Failed to authenticate.", map[string]any{
			"identity": fieldError("Failed to authenticate."),
		})
	default:
		if state := requestLogStateFromContext(r.Context()); state != nil {
			state.setError(sanitizeErrorForLog(err))
		}
		writeError(w, http.StatusInternalServerError, "Something went wrong while processing your request.", nil)
	}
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
