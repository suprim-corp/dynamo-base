package core

import (
	"context"
	"errors"

	"github.com/suprim-corp/dynamo-base/internal/filter"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

const maxIndexStateRetries = 3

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
	if collectionType(col) == CollectionTypeView {
		return nil, &ValidationError{Fields: map[string]string{"collection": "Unsupported collection type."}}
	}

	for attempt := 0; ; attempt++ {
		rule := collectionRule(col, "createRule")
		if rule == nil && !actor.IsSuper() {
			return nil, ErrForbidden
		}

		rec, err := buildRecord(col, nil, body, true)
		if err != nil {
			return nil, err
		}
		if err := a.validateRelationValues(ctx, col, rec); err != nil {
			return nil, err
		}
		if err := validateIndexedRecord(col, rec); err != nil {
			return nil, err
		}
		if err := a.checkUniqueAuthEmail(ctx, col, rec, ""); err != nil {
			return nil, err
		}

		ok, err := ruleAllows(rule, actor.IsSuper(), a.ruleContext(ctx, col, rec, actor, body, ruleString(rule)))
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, ErrForbidden
		}

		err = a.st.CreateRecord(ctx, collectionID(col), rec, recordIndexState(col))
		if errors.Is(err, store.ErrIndexStateChanged) && attempt < maxIndexStateRetries {
			col, err = a.refreshCollection(ctx, col)
			if err != nil {
				return nil, err
			}
			continue
		}
		switch {
		case err == nil:
			return a.presentRecordWithExpand(ctx, col, rec, actor, false, q)
		case errors.Is(err, store.ErrConflict):
			return nil, &ValidationError{Fields: map[string]string{"id": "ID already exists."}}
		case errors.Is(err, store.ErrIndexValueTooLarge), errors.Is(err, store.ErrUnsupportedIndexValue):
			return nil, indexValidationError(err)
		default:
			return nil, err
		}
	}
}

func (a *App) UpdateRecord(ctx context.Context, col map[string]any, id string, body map[string]any, actor *Actor, q map[string][]string) (map[string]any, error) {
	for attempt := 0; ; attempt++ {
		existing, err := a.st.GetRecord(ctx, collectionID(col), id)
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

		rec, err := buildRecord(col, existing, body, false)
		if err != nil {
			return nil, err
		}
		if err := a.validateRelationValues(ctx, col, rec); err != nil {
			return nil, err
		}
		if err := validateIndexedRecord(col, rec); err != nil {
			return nil, err
		}
		if err := a.checkUniqueAuthEmail(ctx, col, rec, id); err != nil {
			return nil, err
		}

		err = a.st.PutRecord(ctx, collectionID(col), existing, rec, recordIndexState(col))
		if errors.Is(err, store.ErrIndexStateChanged) && attempt < maxIndexStateRetries {
			col, err = a.refreshCollection(ctx, col)
			if err != nil {
				return nil, err
			}
			continue
		}
		switch {
		case err == nil:
			if collectionIsAuth(col) {
				a.realtime.syncAuthRecord(col, "update", rec)
			}
			return a.presentRecordWithExpand(ctx, col, rec, actor, false, q)
		case errors.Is(err, store.ErrIndexValueTooLarge), errors.Is(err, store.ErrUnsupportedIndexValue):
			return nil, indexValidationError(err)
		case errors.Is(err, store.ErrNotFound):
			return nil, ErrNotFound
		default:
			return nil, err
		}
	}
}

func (a *App) DeleteRecord(ctx context.Context, col map[string]any, id string, actor *Actor) error {
	for attempt := 0; ; attempt++ {
		existing, err := a.st.GetRecord(ctx, collectionID(col), id)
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

		err = a.st.DeleteRecord(ctx, collectionID(col), id, existing, recordIndexState(col))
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
			if collectionIsAuth(col) {
				a.realtime.syncAuthRecord(col, "delete", existing)
			}
			if cascadeErr := a.cascadeRelationDeletes(ctx, collectionID(col), id, map[string]bool{}); cascadeErr != nil {
				return cascadeErr
			}
		}
		return err
	}
}
