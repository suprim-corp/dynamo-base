package core

import (
	"context"
	"errors"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

// maxBatchRetries bounds how often a batch is replayed after a concurrent
// change invalidated one of the records it read.
const maxBatchRetries = 3

// BatchAction is a record operation inside a batch request.
type BatchAction string

const (
	BatchCreate BatchAction = "create"
	BatchUpdate BatchAction = "update"
	BatchUpsert BatchAction = "upsert"
	BatchDelete BatchAction = "delete"
)

// BatchRequest is one record operation of a batch.
type BatchRequest struct {
	Action     BatchAction
	Collection string
	ID         string
	Body       map[string]any
	Uploads    []FileUpload
	Query      map[string][]string
}

// BatchResult is the response of one successful batch request. Body is nil
// for deletes.
type BatchResult struct {
	Status int
	Body   any
}

// BatchRequestError reports the request that made the batch fail. Nothing of
// the batch is stored when it is returned.
type BatchRequestError struct {
	Index  int
	Action BatchAction
	Err    error
}

func (e *BatchRequestError) Error() string { return e.Err.Error() }
func (e *BatchRequestError) Unwrap() error { return e.Err }

// ExecuteBatch runs the requests in order with the actor's permissions and
// stores all their record writes in one DynamoDB transaction. Each request
// sees the writes of the requests before it. Either every request succeeds
// and all writes are stored, or an error is returned and nothing is stored.
func (a *App) ExecuteBatch(ctx context.Context, reqs []BatchRequest, actor *Actor) ([]BatchResult, error) {
	for attempt := 0; ; attempt++ {
		results, err := a.runBatchAttempt(ctx, reqs, actor)
		if err == nil || attempt >= maxBatchRetries || !batchRetryable(err) {
			return results, batchFinalError(err)
		}
	}
}

func (a *App) runBatchAttempt(ctx context.Context, reqs []BatchRequest, actor *Actor) ([]BatchResult, error) {
	effects := &batchEffects{outerApp: a}
	overlay := newBatchStore(a.st, effects)
	run := &App{st: overlay, realtime: a.realtime, batch: effects, hooks: a.Hooks(), hooksMu: a.hooksMu, authHooks: a.AuthHooks(), authHooksMu: a.authHooksMu}
	if a.blobs != nil {
		run.blobs = &batchBlobs{Store: a.blobs, effects: effects}
	}
	cleanup := context.WithoutCancel(ctx)

	results := make([]BatchResult, 0, len(reqs))
	for i, req := range reqs {
		overlay.request = i
		res, err := run.runBatchRequest(ctx, req, actor)
		if err != nil {
			a.deleteObjectKeys(cleanup, effects.uploaded)
			return nil, &BatchRequestError{Index: i, Action: req.Action, Err: err}
		}
		results = append(results, res)
	}

	// The commit must not be abandoned halfway by a request timeout or a
	// client disconnect: that would leave its outcome unknown.
	writes, requests := overlay.writes()
	err := a.st.CommitRecordWrites(cleanup, writes)
	if err != nil {
		if store.IsDefiniteWriteFailure(err) {
			a.deleteObjectKeys(cleanup, effects.uploaded)
		}
		var writeErr *store.RecordWriteError
		if errors.As(err, &writeErr) && writeErr.Write < len(requests) {
			i := requests[writeErr.Write]
			return nil, &BatchRequestError{Index: i, Action: reqs[i].Action, Err: commitWriteError(writeErr.Err)}
		}
		return nil, err
	}
	for _, fn := range effects.afterCommit {
		fn(cleanup)
	}
	return results, nil
}

func (a *App) runBatchRequest(ctx context.Context, req BatchRequest, actor *Actor) (BatchResult, error) {
	col, err := a.st.GetCollection(ctx, req.Collection)
	if err != nil {
		return BatchResult{}, err
	}
	switch req.Action {
	case BatchCreate:
		rec, err := a.createRecord(ctx, col, req.Body, req.Uploads, actor, req.Query)
		return BatchResult{Status: 200, Body: rec}, err
	case BatchUpdate:
		rec, err := a.updateRecord(ctx, col, req.ID, req.Body, req.Uploads, actor, req.Query)
		return BatchResult{Status: 200, Body: rec}, err
	case BatchUpsert:
		if id := strVal(req.Body, "id"); id != "" {
			if _, err := a.st.GetRecord(ctx, collectionID(col), id); err == nil {
				rec, err := a.updateRecord(ctx, col, id, req.Body, req.Uploads, actor, req.Query)
				return BatchResult{Status: 200, Body: rec}, err
			} else if !errors.Is(err, store.ErrNotFound) {
				return BatchResult{}, err
			}
		}
		rec, err := a.createRecord(ctx, col, req.Body, req.Uploads, actor, req.Query)
		return BatchResult{Status: 200, Body: rec}, err
	case BatchDelete:
		if err := a.DeleteRecord(ctx, col, req.ID, actor); err != nil {
			return BatchResult{}, err
		}
		return BatchResult{Status: 204}, nil
	}
	return BatchResult{}, &ValidationError{Fields: map[string]string{"method": "Unsupported batch action."}}
}

// commitWriteError maps a commit condition failure of one record to the error
// the single-record API returns for it.
func commitWriteError(err error) error {
	switch {
	case errors.Is(err, store.ErrConflict):
		return &ValidationError{Fields: map[string]string{"id": "ID already exists."}}
	case errors.Is(err, store.ErrIndexValueTooLarge), errors.Is(err, store.ErrUnsupportedIndexValue):
		return indexValidationError(err)
	}
	return err
}

func batchRetryable(err error) bool {
	return errors.Is(err, store.ErrRecordModified) ||
		errors.Is(err, store.ErrIndexStateChanged) ||
		errors.Is(err, store.ErrTransactionConflict)
}

// batchFinalError reports a concurrent change that outlived the retries as a
// plain ErrRecordModified, which the API returns as 409 for the whole batch.
func batchFinalError(err error) error {
	if err != nil && batchRetryable(err) {
		return ErrRecordModified
	}
	return err
}
