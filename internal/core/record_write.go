package core

import (
	"context"
	"errors"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

func (a *App) validateRecordForWrite(ctx context.Context, col, rec map[string]any, excludeID string) error {
	if err := a.validateRelationValues(ctx, col, rec); err != nil {
		return err
	}
	if err := validateIndexedRecord(col, rec); err != nil {
		return err
	}
	return a.checkUniqueAuthEmail(ctx, col, rec, excludeID)
}

func (a *App) createRecord(ctx context.Context, col map[string]any, body map[string]any, uploads []FileUpload, actor *Actor, q map[string][]string) (map[string]any, error) {
	if collectionType(col) == CollectionTypeView {
		return nil, &ValidationError{Fields: map[string]string{"collection": "Unsupported collection type."}}
	}

	for attempt := 0; ; attempt++ {
		rule := collectionRule(col, "createRule")
		if rule == nil && !actor.IsSuper() {
			return nil, ErrForbidden
		}

		prepared, err := prepareRecordFiles(col, nil, body, uploads, true)
		if err != nil {
			return nil, err
		}
		rec, err := buildRecordWithFiles(col, nil, prepared.Body, true, prepared.Values)
		if err != nil {
			return nil, err
		}
		if err := a.validateRecordForWrite(ctx, col, rec, ""); err != nil {
			return nil, err
		}

		rec, err = a.runPreHooks(ctx, RecordCreate, col, rec, nil, actor)
		if err != nil {
			return nil, err
		}
		if err := a.validateRecordForWrite(ctx, col, rec, ""); err != nil {
			return nil, err
		}
		ok, err := ruleAllows(rule, actor.IsSuper(), a.ruleContext(ctx, col, rec, actor, body, ruleString(rule)))
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, ErrForbidden
		}

		uploaded, err := a.uploadPreparedFiles(ctx, collectionID(col), strVal(rec, "id"), prepared.Pending)
		if err != nil {
			return nil, err
		}
		err = a.st.CreateRecord(ctx, collectionID(col), rec, recordIndexState(col))
		if err == nil {
			if a.batch != nil {
				hookApp := a.batch.hookApp()
				if hookApp == nil {
					hookApp = a
				}
				a.batch.onCommit(func(commitCtx context.Context) { hookApp.runPostHooks(commitCtx, RecordCreate, col, rec, nil, actor) })
			} else {
				a.runPostHooks(ctx, RecordCreate, col, rec, nil, actor)
			}
			return a.presentRecordWithExpand(ctx, col, rec, actor, false, q)
		}
		a.deleteObjectKeys(ctx, uploaded)
		if errors.Is(err, store.ErrIndexStateChanged) && attempt < maxIndexStateRetries {
			col, err = a.refreshCollection(ctx, col)
			if err != nil {
				return nil, err
			}
			continue
		}
		switch {
		case errors.Is(err, store.ErrConflict):
			return nil, &ValidationError{Fields: map[string]string{"id": "ID already exists."}}
		case errors.Is(err, store.ErrIndexValueTooLarge), errors.Is(err, store.ErrUnsupportedIndexValue):
			return nil, indexValidationError(err)
		default:
			return nil, err
		}
	}
}

func (a *App) updateRecord(ctx context.Context, col map[string]any, id string, body map[string]any, uploads []FileUpload, actor *Actor, q map[string][]string) (map[string]any, error) {
	for attempt := 0; ; attempt++ {
		existing, rev, err := a.st.GetRecordWithRev(ctx, collectionID(col), id)
		if err != nil {
			return nil, err
		}

		rule := collectionRule(col, "updateRule")
		if rule == nil && !actor.IsSuper() {
			return nil, ErrForbidden
		}
		if rule != nil && *rule != "" {
			ok, err := ruleAllows(rule, actor.IsSuper(), a.ruleContext(ctx, col, existing, actor, body, ruleString(rule)))
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, ErrNotFound
			}
		}

		prepared, err := prepareRecordFiles(col, existing, body, uploads, false)
		if err != nil {
			return nil, err
		}
		rec, err := buildRecordWithFiles(col, existing, prepared.Body, false, prepared.Values)
		if err != nil {
			return nil, err
		}
		if err := a.validateRecordForWrite(ctx, col, rec, id); err != nil {
			return nil, err
		}
		rec, err = a.runPreHooks(ctx, RecordUpdate, col, rec, existing, actor)
		if err != nil {
			return nil, err
		}
		if err := a.validateRecordForWrite(ctx, col, rec, id); err != nil {
			return nil, err
		}

		uploaded, err := a.uploadPreparedFiles(ctx, collectionID(col), id, prepared.Pending)
		if err != nil {
			return nil, err
		}
		err = a.st.PutRecordIfRev(ctx, collectionID(col), existing, rec, recordIndexState(col), rev)
		if err != nil {
			a.deleteObjectKeys(ctx, uploaded)
			if errors.Is(err, store.ErrRecordModified) && attempt < maxRecordWriteRetries {
				continue
			}
			if errors.Is(err, store.ErrIndexStateChanged) && attempt < maxIndexStateRetries {
				col, err = a.refreshCollection(ctx, col)
				if err != nil {
					return nil, err
				}
				continue
			}
			switch {
			case errors.Is(err, store.ErrIndexValueTooLarge), errors.Is(err, store.ErrUnsupportedIndexValue):
				return nil, indexValidationError(err)
			case errors.Is(err, store.ErrNotFound):
				return nil, ErrNotFound
			default:
				return nil, err
			}
		}
		a.deleteReplacedFiles(ctx, col, id, prepared.Old, prepared.New)
		if collectionIsAuth(col) {
			if strVal(existing, "tokenKey") != strVal(rec, "tokenKey") {
				a.revokeEphemeralAuthTokens(ctx, col, id)
			}
			a.syncAuthRecord(col, "update", rec)
		}
		if a.batch != nil {
			hookApp := a.batch.hookApp()
			if hookApp == nil {
				hookApp = a
			}
			a.batch.onCommit(func(commitCtx context.Context) {
				hookApp.runPostHooks(commitCtx, RecordUpdate, col, rec, existing, actor)
			})
		} else {
			a.runPostHooks(ctx, RecordUpdate, col, rec, existing, actor)
		}
		return a.presentRecordWithExpand(ctx, col, rec, actor, false, q)
	}
}
