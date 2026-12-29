package api

import (
	"net/http"
)

func (s *Server) handleRecordsList(w http.ResponseWriter, r *http.Request) {
	col, ok := s.loadCollection(w, r)
	if !ok {
		return
	}
	actor := s.actor(r)
	res, err := s.app.ListRecords(r.Context(), col, actor, r.URL.Query())
	if err != nil {
		s.handleError(w, r, err, "Failed to load the records.")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleRecordView(w http.ResponseWriter, r *http.Request) {
	col, ok := s.loadCollection(w, r)
	if !ok {
		return
	}
	actor := s.actor(r)
	rec, err := s.app.ViewRecord(r.Context(), col, r.PathValue("id"), actor, r.URL.Query())
	if err != nil {
		s.handleError(w, r, err, "")
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleRecordCreate(w http.ResponseWriter, r *http.Request) {
	col, ok := s.loadCollection(w, r)
	if !ok {
		return
	}
	body, err := decodeBody(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Failed to read the submitted data.", nil)
		return
	}
	actor := s.actor(r)
	rec, err := s.app.CreateRecord(r.Context(), col, body, actor, r.URL.Query())
	if err != nil {
		s.handleError(w, r, err, "Failed to create record.")
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleRecordUpdate(w http.ResponseWriter, r *http.Request) {
	col, ok := s.loadCollection(w, r)
	if !ok {
		return
	}
	body, err := decodeBody(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Failed to read the submitted data.", nil)
		return
	}
	actor := s.actor(r)
	rec, err := s.app.UpdateRecord(r.Context(), col, r.PathValue("id"), body, actor, r.URL.Query())
	if err != nil {
		s.handleError(w, r, err, "Failed to update record.")
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleRecordDelete(w http.ResponseWriter, r *http.Request) {
	col, ok := s.loadCollection(w, r)
	if !ok {
		return
	}
	actor := s.actor(r)
	if err := s.app.DeleteRecord(r.Context(), col, r.PathValue("id"), actor); err != nil {
		s.handleError(w, r, err, "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
