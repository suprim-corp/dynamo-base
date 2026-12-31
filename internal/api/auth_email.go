package api

import (
	"errors"
	"log"
	"net/http"

	"github.com/suprim-corp/dynamo-base/internal/core"
)

func (s *Server) handleRequestVerification(w http.ResponseWriter, r *http.Request) {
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
	err = s.app.RequestVerification(r.Context(), col, email, s.clientIP(r))
	if err != nil && !errors.Is(err, core.ErrMailDelivery) {
		s.handleError(w, r, err, "An error occurred while validating the submitted data.")
		return
	}
	if err != nil {
		log.Printf("[mail] request verification failed: %v", err)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleConfirmVerification(w http.ResponseWriter, r *http.Request) {
	col, ok := s.loadCollection(w, r)
	if !ok {
		return
	}
	body, err := decodeBody(r)
	if err != nil {
		writeDecodeError(w, err, "An error occurred while loading the submitted data.")
		return
	}
	token, _ := body["token"].(string)
	if err := s.app.ConfirmVerification(r.Context(), col, token, s.clientIP(r)); err != nil {
		s.handleError(w, r, err, "Failed to confirm verification.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRequestPasswordReset(w http.ResponseWriter, r *http.Request) {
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
	err = s.app.RequestPasswordReset(r.Context(), col, email, s.clientIP(r))
	if err != nil && !errors.Is(err, core.ErrMailDelivery) {
		s.handleError(w, r, err, "An error occurred while validating the submitted data.")
		return
	}
	if err != nil {
		log.Printf("[mail] request password reset failed: %v", err)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleConfirmPasswordReset(w http.ResponseWriter, r *http.Request) {
	col, ok := s.loadCollection(w, r)
	if !ok {
		return
	}
	body, err := decodeBody(r)
	if err != nil {
		writeDecodeError(w, err, "An error occurred while loading the submitted data.")
		return
	}
	token, _ := body["token"].(string)
	password, _ := body["password"].(string)
	passwordConfirm, _ := body["passwordConfirm"].(string)
	if err := s.app.ConfirmPasswordReset(r.Context(), col, token, password, passwordConfirm, s.clientIP(r)); err != nil {
		s.handleError(w, r, err, "Failed to reset password.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRequestEmailChange(w http.ResponseWriter, r *http.Request) {
	col, ok := s.loadCollection(w, r)
	if !ok {
		return
	}
	body, err := decodeBody(r)
	if err != nil {
		writeDecodeError(w, err, "An error occurred while loading the submitted data.")
		return
	}
	newEmail, _ := body["newEmail"].(string)
	actor := s.actor(r)
	if err := s.app.RequestEmailChange(r.Context(), col, actor, newEmail, s.clientIP(r)); err != nil {
		s.handleError(w, r, err, "Failed to request email change.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleConfirmEmailChange(w http.ResponseWriter, r *http.Request) {
	col, ok := s.loadCollection(w, r)
	if !ok {
		return
	}
	body, err := decodeBody(r)
	if err != nil {
		writeDecodeError(w, err, "An error occurred while loading the submitted data.")
		return
	}
	token, _ := body["token"].(string)
	password, _ := body["password"].(string)
	if err := s.app.ConfirmEmailChange(r.Context(), col, token, password, s.clientIP(r)); err != nil {
		s.handleError(w, r, err, "Failed to confirm email change.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
