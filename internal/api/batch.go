package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/core"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

// handleBatch runs a PocketBase-compatible batch of record requests as one
// atomic DynamoDB transaction.
func (s *Server) handleBatch(w http.ResponseWriter, r *http.Request) {
	settings, err := s.app.GetSettings(r.Context())
	if err != nil {
		s.handleError(w, r, err, "")
		return
	}
	if !settings.Batch.Enabled {
		writeError(w, http.StatusForbidden, "Batch requests are not allowed.", nil)
		return
	}
	parts, err := decodeBatch(r)
	if err != nil {
		var itemErr *batchItemError
		if errors.As(err, &itemErr) {
			writeBatchFailure(w, itemErr.index, newAPIError(http.StatusBadRequest, "Unknown batch request action.", nil))
			return
		}
		var verr *core.ValidationError
		if errors.As(err, &verr) {
			s.handleError(w, r, err, "Failed to read the submitted batch data.")
			return
		}
		writeDecodeError(w, err, "Failed to read the submitted batch data.")
		return
	}
	if len(parts) == 0 || len(parts) > settings.Batch.MaxRequests {
		writeError(w, http.StatusBadRequest, "Invalid batch request data.", map[string]any{
			"requests": map[string]any{
				"code":    "validation_length_out_of_range",
				"message": "The batch must contain between 1 and " + strconv.Itoa(settings.Batch.MaxRequests) + " requests.",
			},
		})
		return
	}

	reqs := make([]core.BatchRequest, len(parts))
	for i, part := range parts {
		reqs[i] = part.req
		reqs[i].Uploads = part.uploads
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(settings.Batch.Timeout)*time.Second)
	defer cancel()
	results, err := s.app.ExecuteBatch(ctx, reqs, s.actor(r))
	if err != nil {
		s.writeBatchError(w, r, err)
		return
	}
	out := make([]map[string]any, len(results))
	for i, res := range results {
		out[i] = map[string]any{"status": res.Status, "body": res.Body}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) writeBatchError(w http.ResponseWriter, r *http.Request, err error) {
	var limitErr *store.WriteLimitError
	if errors.As(err, &limitErr) {
		writeError(w, http.StatusBadRequest, "The batch is too large for one DynamoDB transaction.", map[string]any{
			"requests": map[string]any{
				"code":    "batch_too_large",
				"message": limitErr.Error() + ". Split the batch into smaller batches.",
			},
		})
		return
	}
	if errors.Is(err, store.ErrTransactionRejected) {
		writeError(w, http.StatusBadRequest, "The batch is too large for one DynamoDB transaction.", map[string]any{
			"requests": map[string]any{
				"code":    "batch_too_large",
				"message": "DynamoDB rejected the transaction, for example because it is larger than 4 MB. Split the batch into smaller batches.",
			},
		})
		return
	}
	if errors.Is(err, context.DeadlineExceeded) {
		writeError(w, http.StatusBadRequest, "Batch transaction timeout.", nil)
		return
	}
	var reqErr *core.BatchRequestError
	if errors.As(err, &reqErr) {
		resp, _ := errorResponse(reqErr.Err, "")
		if resp.Status == http.StatusInternalServerError {
			s.logBatchError(r, reqErr.Err)
		}
		writeBatchFailure(w, reqErr.Index, resp)
		return
	}
	s.handleError(w, r, err, "Batch transaction failed.")
}

// writeBatchFailure writes PocketBase's batch failure shape: a 400 whose
// data.requests.N holds the response of the failed request.
func writeBatchFailure(w http.ResponseWriter, index int, resp apiError) {
	writeError(w, http.StatusBadRequest, "Batch transaction failed.", map[string]any{
		"requests": map[string]any{
			strconv.Itoa(index): map[string]any{
				"code":     "batch_request_failed",
				"message":  "Batch request failed.",
				"response": resp,
			},
		},
	})
}

func (s *Server) logBatchError(r *http.Request, err error) {
	if state := requestLogStateFromContext(r.Context()); state != nil {
		state.setError(sanitizeErrorForLog(err))
	}
}
