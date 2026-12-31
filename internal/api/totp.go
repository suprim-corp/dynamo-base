package api

import (
	"net/http"
)

func (s *Server) handleTOTPEnroll(w http.ResponseWriter, r *http.Request) {
	col, ok := s.loadCollection(w, r)
	if !ok {
		return
	}
	body, err := decodeBody(r)
	if err != nil {
		writeDecodeError(w, err, "An error occurred while loading the submitted data.")
		return
	}
	password, _ := body["password"].(string)
	secret, otpauthURL, err := s.app.EnrollTOTP(r.Context(), col, s.actor(r), password, s.clientIP(r))
	if err != nil {
		s.handleError(w, r, err, "Failed to start TOTP enrollment.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"secret":     secret,
		"otpauthUrl": otpauthURL,
	})
}

func (s *Server) handleTOTPConfirm(w http.ResponseWriter, r *http.Request) {
	col, ok := s.loadCollection(w, r)
	if !ok {
		return
	}
	body, err := decodeBody(r)
	if err != nil {
		writeDecodeError(w, err, "An error occurred while loading the submitted data.")
		return
	}
	code, _ := body["code"].(string)
	if code == "" {
		writeError(w, http.StatusBadRequest, "An error occurred while validating the submitted data.", map[string]any{
			"code": fieldError("Cannot be blank."),
		})
		return
	}
	if err := s.app.ConfirmTOTP(r.Context(), col, s.actor(r), code, s.clientIP(r)); err != nil {
		s.handleError(w, r, err, "Failed to confirm TOTP enrollment.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTOTPDisable(w http.ResponseWriter, r *http.Request) {
	col, ok := s.loadCollection(w, r)
	if !ok {
		return
	}
	body, err := decodeBody(r)
	if err != nil {
		writeDecodeError(w, err, "An error occurred while loading the submitted data.")
		return
	}
	password, _ := body["password"].(string)
	if err := s.app.DisableTOTP(r.Context(), col, s.actor(r), password, s.clientIP(r)); err != nil {
		s.handleError(w, r, err, "Failed to disable TOTP.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAuthWithTOTP(w http.ResponseWriter, r *http.Request) {
	col, ok := s.loadCollection(w, r)
	if !ok {
		return
	}
	body, err := decodeBody(r)
	if err != nil {
		writeDecodeError(w, err, "An error occurred while loading the submitted data.")
		return
	}
	mfaID, _ := body["mfaId"].(string)
	if mfaID == "" {
		mfaID = r.URL.Query().Get("mfaId")
	}
	code, _ := body["code"].(string)
	verr := map[string]any{}
	if mfaID == "" {
		verr["mfaId"] = fieldError("Cannot be blank.")
	}
	if code == "" {
		verr["code"] = fieldError("Cannot be blank.")
	}
	if len(verr) > 0 {
		writeError(w, http.StatusBadRequest, "An error occurred while validating the submitted data.", verr)
		return
	}
	token, rec, err := s.app.AuthWithTOTP(r.Context(), col, mfaID, code, s.clientIP(r))
	s.writeAuthResult(w, r, token, rec, err, "Failed to authenticate.")
}
