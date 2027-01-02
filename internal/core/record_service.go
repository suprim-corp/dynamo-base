package core

import (
	"context"
	"errors"

	"github.com/suprim-corp/dynamo-base/internal/filter"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

const (
	maxIndexStateRetries  = 3
	maxRecordWriteRetries = 5
)

func ruleAllows(rule *string, super bool, fctx *filter.Context) (bool, error) {
	if super {
		return true, nil
	}
	if rule == nil {
		return false, nil
	}
	if *rule == "" {
		return true, nil
	}
	return filter.Match(*rule, fctx)
}

func ruleString(rule *string) string {
	if rule == nil {
		return ""
	}
	return *rule
}

func (a *App) refreshCollection(ctx context.Context, col map[string]any) (map[string]any, error) {
	return a.st.GetCollection(ctx, collectionID(col))
}

func (a *App) ViewRecord(ctx context.Context, col map[string]any, id string, actor *Actor, q map[string][]string) (map[string]any, error) {
	rec, err := a.st.GetRecord(ctx, collectionID(col), id)
	if err != nil {
		return nil, err
	}

	rule := collectionRule(col, "viewRule")
	if rule == nil && !actor.IsSuper() {
		return nil, ErrForbidden
	}
	if rule != nil && *rule != "" {
		fctx := a.ruleContext(ctx, col, rec, actor, nil, *rule)
		ok, err := ruleAllows(rule, actor.IsSuper(), fctx)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, ErrNotFound
		}
	}

	return a.presentRecordWithExpand(ctx, col, rec, actor, false, q)
}

func (a *App) CreateRecord(ctx context.Context, col map[string]any, body map[string]any, actor *Actor, q map[string][]string) (map[string]any, error) {
	return a.createRecord(ctx, col, body, nil, actor, q)
}

func (a *App) CreateRecordWithFiles(ctx context.Context, col map[string]any, body map[string]any, uploads []FileUpload, actor *Actor, q map[string][]string) (map[string]any, error) {
	return a.createRecord(ctx, col, body, uploads, actor, q)
}

func (a *App) UpdateRecord(ctx context.Context, col map[string]any, id string, body map[string]any, actor *Actor, q map[string][]string) (map[string]any, error) {
	return a.updateRecord(ctx, col, id, body, nil, actor, q)
}

func (a *App) UpdateRecordWithFiles(ctx context.Context, col map[string]any, id string, body map[string]any, uploads []FileUpload, actor *Actor, q map[string][]string) (map[string]any, error) {
	return a.updateRecord(ctx, col, id, body, uploads, actor, q)
}

func (a *App) DeleteRecord(ctx context.Context, col map[string]any, id string, actor *Actor) error {
	for attempt := 0; ; attempt++ {
		existing, rev, err := a.st.GetRecordWithRev(ctx, collectionID(col), id)
		if err != nil {
			return err
		}

		rule := collectionRule(col, "deleteRule")
		if rule == nil && !actor.IsSuper() {
			return ErrForbidden
		}
		if rule != nil && *rule != "" {
			ok, err := ruleAllows(rule, actor.IsSuper(), a.ruleContext(ctx, col, existing, actor, nil, ruleString(rule)))
			if err != nil {
				return err
			}
			if !ok {
				return ErrNotFound
			}
		}
		_, err = a.runPreHooks(ctx, RecordDelete, col, existing, existing, actor)
		if err != nil {
			return err
		}

		err = a.st.DeleteRecordIfRev(ctx, collectionID(col), id, existing, recordIndexState(col), rev)
		if errors.Is(err, store.ErrRecordModified) && attempt < maxRecordWriteRetries {
			continue
		}
		if errors.Is(err, store.ErrIndexStateChanged) && attempt < maxIndexStateRetries {
			col, err = a.refreshCollection(ctx, col)
			if err != nil {
				return err
			}
			continue
		}
		if errors.Is(err, store.ErrIndexValueTooLarge) || errors.Is(err, store.ErrUnsupportedIndexValue) {
			return indexValidationError(err)
		}
		if err == nil {
			a.deleteRecordFiles(ctx, col, existing)
			a.deleteAuthTokensForRecord(ctx, col, strVal(existing, "id"))
			_ = a.st.DeleteOAuth2LinksForRecord(ctx, collectionID(col), strVal(existing, "id"))
			if collectionIsAuth(col) {
				a.syncAuthRecord(col, "delete", existing)
			}
			if cascadeErr := a.cascadeRelationDeletes(ctx, col, id, map[string]bool{}); cascadeErr != nil {
				return cascadeErr
			}
			if a.batch == nil {
				a.runPostHooks(ctx, RecordDelete, col, existing, existing, actor)
			}
		}
		return err
	}
}

func (a *App) postDeleteHook(ctx context.Context, col, rec map[string]any, actor *Actor) {
	if a.batch != nil {
		hookApp := a.batch.hookApp()
		if hookApp == nil {
			hookApp = a
		}
		a.batch.onCommit(func(commitCtx context.Context) {
			hookApp.runPostHooks(commitCtx, RecordDelete, col, rec, rec, actor)
		})
		return
	}
	a.runPostHooks(ctx, RecordDelete, col, rec, rec, actor)
}
