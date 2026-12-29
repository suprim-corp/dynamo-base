package api

import (
	"errors"
	"net/http"

	"github.com/suprim-corp/dynamo-base/internal/core"
)

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"code":    200,
		"message": "API is healthy.",
		"data":    map[string]any{},
	})
}

func (s *Server) handleAuthWithPassword(w http.ResponseWriter, r *http.Request) {
	col, ok := s.loadCollection(w, r)
	if !ok {
		return
	}
	body, err := decodeBody(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "An error occurred while loading the submitted data.", nil)
		return
	}

	identity, _ := body["identity"].(string)
	password, _ := body["password"].(string)
	verr := map[string]any{}
	if identity == "" {
		verr["identity"] = fieldError("Cannot be blank.")
	}
	if password == "" {
		verr["password"] = fieldError("Cannot be blank.")
	}
	if len(verr) > 0 {
		writeError(w, http.StatusBadRequest, "An error occurred while validating the submitted data.", verr)
		return
	}

	token, rec, err := s.app.AuthWithPassword(r.Context(), col, identity, password)
	if err != nil {
		s.handleError(w, r, err, "Failed to authenticate.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token":  token,
		"record": rec,
	})
}

func (s *Server) handleAuthRefresh(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.loadCollection(w, r); !ok {
		return
	}
	token := authTokenFromRequest(r)
	if token == "" {
		writeError(w, http.StatusNotFound, "Missing auth record context.", nil)
		return
	}
	newToken, rec, err := s.app.AuthRefresh(r.Context(), token)
	if err != nil {
		if errors.Is(err, core.ErrAuth) {
			writeError(w, http.StatusNotFound, "Missing auth record context.", nil)
			return
		}
		s.handleError(w, r, err, "Failed to refresh auth token.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token":  newToken,
		"record": rec,
	})
}
