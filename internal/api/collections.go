package api

import (
	"errors"
	"net/http"

	"github.com/suprim-corp/dynamo-base/internal/core"
)

func (s *Server) handleCollectionsList(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSuperuser(w, r); !ok {
		return
	}
	res, err := s.app.ListCollections(r.Context(), r.URL.Query())
	if err != nil {
		s.handleError(w, r, err, "Failed to load the collections.")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCollectionView(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSuperuser(w, r); !ok {
		return
	}
	col, err := s.app.GetCollection(r.Context(), r.PathValue("collection"))
	if err != nil {
		if errors.Is(err, core.ErrNotFound) {
			writeError(w, http.StatusNotFound, "Missing collection context.", nil)
			return
		}
		s.handleError(w, r, err, "")
		return
	}
	writeJSON(w, http.StatusOK, core.PresentCollection(col))
}

func (s *Server) handleCollectionCreate(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSuperuser(w, r); !ok {
		return
	}
	body, err := decodeBody(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "An error occurred while loading the submitted data.", nil)
		return
	}
	col, err := s.app.CreateCollection(r.Context(), body)
	if err != nil {
		s.handleError(w, r, err, "Failed to create collection.")
		return
	}
	writeJSON(w, http.StatusOK, col)
}

func (s *Server) handleCollectionUpdate(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSuperuser(w, r); !ok {
		return
	}
	body, err := decodeBody(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "An error occurred while loading the submitted data.", nil)
		return
	}
	col, err := s.app.UpdateCollection(r.Context(), r.PathValue("collection"), body)
	if err != nil {
		if errors.Is(err, core.ErrNotFound) {
			writeError(w, http.StatusNotFound, "Missing collection context.", nil)
			return
		}
		s.handleError(w, r, err, "Failed to update collection.")
		return
	}
	writeJSON(w, http.StatusOK, col)
}

func (s *Server) handleCollectionDelete(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSuperuser(w, r); !ok {
		return
	}
	if err := s.app.DeleteCollection(r.Context(), r.PathValue("collection")); err != nil {
		if errors.Is(err, core.ErrNotFound) {
			writeError(w, http.StatusNotFound, "Missing collection context.", nil)
			return
		}
		s.handleError(w, r, err, "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleCollectionTruncate(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireSuperuser(w, r); !ok {
		return
	}
	if err := s.app.TruncateCollection(r.Context(), r.PathValue("collection")); err != nil {
		if errors.Is(err, core.ErrNotFound) {
			writeError(w, http.StatusNotFound, "Missing collection context.", nil)
			return
		}
		s.handleError(w, r, err, "")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
