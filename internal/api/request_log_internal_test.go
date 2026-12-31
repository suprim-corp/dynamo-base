package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandleErrorStoresSanitizedCauseForRequestLog(t *testing.T) {
	s := &Server{}
	state := &requestLogState{}
	req := httptest.NewRequest(http.MethodGet, "/api/collections", nil)
	req = req.WithContext(context.WithValue(req.Context(), requestLogContextKey{}, state))
	rec := httptest.NewRecorder()
	s.handleError(rec, req, errors.New("store failed\nbecause disk"), "")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if want := "store failed because disk"; state.Error() != want {
		t.Fatalf("recorded error = %q, want %q", state.Error(), want)
	}
}
