package api

import (
	"errors"
	"log"
	"net/http"

	"github.com/suprim-corp/dynamo-base/internal/core"
)

func (s *Server) handleAuthMethods(w http.ResponseWriter, r *http.Request) {
	col, ok := s.loadCollection(w, r)
	if !ok {
		return
	}
	methods, err := s.app.CollectionAuthMethods(col)
	if err != nil {
		s.handleError(w, r, err, "")
		return
	}
	writeJSON(w, http.StatusOK, methods)
}

func (s *Server) handleRequestOTP(w http.ResponseWriter, r *http.Request) {
	col, ok := s.loadCollection(w, r)
	if !ok {
		return
	}
	body, err := decodeBody(r)
	if err != nil {
		writeDecodeError(w, err, "An error occurred while loading the submitted data.")
		return
	}
	email, _ := body["email"].(string)
	otpID, err := s.app.RequestOTP(r.Context(), col, email, s.clientIP(r))
	if err != nil && !errors.Is(err, core.ErrMailDelivery) {
		s.handleError(w, r, err, "An error occurred while validating the submitted data.")
		return
	}
	if err != nil {
		log.Printf("[mail] request OTP failed: %v", err)
	}
	writeJSON(w, http.StatusOK, map[string]any{"otpId": otpID})
}

func (s *Server) handleAuthWithOTP(w http.ResponseWriter, r *http.Request) {
	col, ok := s.loadCollection(w, r)
	if !ok {
		return
	}
	body, err := decodeBody(r)
	if err != nil {
		writeDecodeError(w, err, "An error occurred while loading the submitted data.")
		return
	}
	otpID, _ := body["otpId"].(string)
	code, _ := body["password"].(string)
	mfaID, _ := body["mfaId"].(string)
	if mfaID == "" {
		mfaID = r.URL.Query().Get("mfaId")
	}
	verr := map[string]any{}
	if otpID == "" {
		verr["otpId"] = fieldError("Cannot be blank.")
	}
	if code == "" {
		verr["password"] = fieldError("Cannot be blank.")
	}
	if len(verr) > 0 {
		writeError(w, http.StatusBadRequest, "An error occurred while validating the submitted data.", verr)
		return
	}
	token, rec, err := s.app.AuthWithOTP(r.Context(), col, otpID, code, mfaID, s.clientIP(r))
	s.writeAuthResult(w, r, token, rec, err, "Failed to authenticate.")
}
