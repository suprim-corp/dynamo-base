package api

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"

	"github.com/suprim-corp/dynamo-base/internal/blobstore"
	"github.com/suprim-corp/dynamo-base/internal/core"
)

func (s *Server) handleFileToken(w http.ResponseWriter, r *http.Request) {
	actor := s.actor(r)
	if actor == nil {
		writeError(w, http.StatusUnauthorized, "Missing auth context.", nil)
		return
	}
	token, err := s.app.IssueFileToken(actor)
	if err != nil {
		s.handleError(w, r, err, "Failed to generate file token.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": token})
}

func (s *Server) handleFileDownload(w http.ResponseWriter, r *http.Request) {
	col, err := s.app.GetCollection(r.Context(), r.PathValue("collection"))
	if err != nil {
		if errors.Is(err, core.ErrNotFound) {
			writeError(w, http.StatusNotFound, "The requested resource wasn't found.", nil)
			return
		}
		s.handleError(w, r, err, "")
		return
	}
	rec, err := s.app.GetRecordRaw(r.Context(), col, r.PathValue("recordId"))
	if err != nil {
		if errors.Is(err, core.ErrNotFound) {
			writeError(w, http.StatusNotFound, "The requested resource wasn't found.", nil)
			return
		}
		s.handleError(w, r, err, "")
		return
	}
	filename := r.PathValue("filename")
	field, ok := s.app.FileFieldForFilename(col, rec, filename)
	if !ok {
		writeError(w, http.StatusNotFound, "The requested resource wasn't found.", nil)
		return
	}

	tokenParam := r.URL.Query().Get("token")
	var actor *core.Actor
	var tokenErr error
	if tokenParam != "" {
		actor, tokenErr = s.app.AuthenticateFileToken(r.Context(), tokenParam)
	}
	if field.Protected {
		if tokenParam == "" || tokenErr != nil || actor == nil {
			writeError(w, http.StatusNotFound, "The requested resource wasn't found.", nil)
			return
		}
	} else if actor == nil {
		actor = s.actor(r)
	}

	allowed, err := s.app.CanAccessFile(r.Context(), col, rec, field, actor)
	if err != nil {
		s.handleError(w, r, err, "")
		return
	}
	if !allowed {
		writeError(w, http.StatusNotFound, "The requested resource wasn't found.", nil)
		return
	}
	obj, err := s.app.OpenFile(r.Context(), col, rec, filename)
	if err != nil {
		if errors.Is(err, blobstore.ErrNotFound) {
			writeError(w, http.StatusNotFound, "The requested resource wasn't found.", nil)
			return
		}
		if errors.Is(err, blobstore.ErrNotConfigured) {
			writeError(w, http.StatusServiceUnavailable, "File storage is not configured.", nil)
			return
		}
		s.handleError(w, r, err, "")
		return
	}
	defer obj.Body.Close()

	contentType := obj.ContentType
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	disposition := "inline"
	if r.URL.Query().Get("download") != "" {
		disposition = "attachment"
	}
	dispositionHeader := mime.FormatMediaType(disposition, map[string]string{"filename": filename})
	if dispositionHeader == "" {
		dispositionHeader = disposition
	}
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("Content-Length", strconv.FormatInt(obj.Size, 10))
	h.Set("Content-Disposition", dispositionHeader)
	h.Set("Cache-Control", "private, max-age=0, must-revalidate")
	if obj.ETag != "" {
		h.Set("ETag", obj.ETag)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, obj.Body)
}
