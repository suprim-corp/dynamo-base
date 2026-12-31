package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/core"
)

func (s *Server) handleSettingsGet(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSuperuser(w, r); !ok {
		return
	}
	settings, err := s.app.GetSettings(r.Context())
	if err != nil {
		s.handleError(w, r, err, "")
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) handleSettingsUpdate(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireSuperuser(w, r)
	if !ok {
		return
	}
	body, err := decodeBody(r)
	if err != nil {
		writeDecodeError(w, err, "Failed to read the submitted data.")
		return
	}
	settings, err := s.app.UpdateSettings(r.Context(), body, actor)
	if err != nil {
		s.handleError(w, r, err, "An error occurred while validating the submitted data.")
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) handleLogsList(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSuperuser(w, r); !ok {
		return
	}
	q := r.URL.Query()
	fields := map[string]string{}
	from, err := parseLogTime(q.Get("from"))
	if err != nil {
		fields["from"] = "Must be an RFC3339 timestamp."
	}
	to, err := parseLogTime(q.Get("to"))
	if err != nil {
		fields["to"] = "Must be an RFC3339 timestamp."
	}
	limit := 0
	if raw := q.Get("limit"); raw != "" {
		parsed, parseErr := strconv.Atoi(raw)
		if parseErr != nil || parsed < 1 {
			fields["limit"] = "Must be an integer between 1 and 200."
		} else {
			limit = parsed
		}
	}
	if len(fields) > 0 {
		writeValidationFields(w, fields)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	page, err := s.app.QueryLogs(ctx, core.LogQuery{
		From:   from,
		To:     to,
		Level:  q.Get("level"),
		Limit:  limit,
		Cursor: q.Get("cursor"),
	})
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			writeError(w, http.StatusGatewayTimeout, "Log query timed out.", nil)
			return
		}
		var verr *core.ValidationError
		if errors.As(err, &verr) {
			writeValidationError(w, verr)
			return
		}
		s.handleError(w, r, err, "An error occurred while validating the submitted data.")
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) handleBackupsGet(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSuperuser(w, r); !ok {
		return
	}
	status, err := s.app.GetBackupStatus(r.Context())
	if err != nil {
		s.handleError(w, r, err, "")
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func parseLogTime(raw string) (time.Time, error) {
	if raw == "" {
		return time.Time{}, nil
	}
	if parsed, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return parsed.UTC(), nil
	}
	return time.Parse(time.RFC3339, raw)
}

func writeValidationFields(w http.ResponseWriter, fields map[string]string) {
	data := make(map[string]any, len(fields))
	for field, message := range fields {
		data[field] = fieldError(message)
	}
	writeError(w, http.StatusBadRequest, "An error occurred while validating the submitted data.", data)
}

func writeValidationError(w http.ResponseWriter, verr *core.ValidationError) {
	writeValidationFields(w, verr.Fields)
}
