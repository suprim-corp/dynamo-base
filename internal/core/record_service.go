package core

import (
	"context"
	"errors"

	"github.com/suprim-corp/dynamo-base/internal/filter"
	"github.com/suprim-corp/dynamo-base/internal/store"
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
		ok, err := ruleAllows(rule, actor.IsSuper(), &filter.Context{Record: rec, Auth: actor.AuthMap()})
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, ErrNotFound
		}
	}

	return applyFields(presentRecord(col, rec, actor, false), firstVal(q, "fields")), nil
}

func (a *App) CreateRecord(ctx context.Context, col map[string]any, body map[string]any, actor *Actor, q map[string][]string) (map[string]any, error) {
	if collectionType(col) == CollectionTypeView {
		return nil, &ValidationError{Fields: map[string]string{"collection": "Unsupported collection type."}}
	}

	rule := collectionRule(col, "createRule")
	if rule == nil && !actor.IsSuper() {
		return nil, ErrForbidden
	}

	rec, err := buildRecord(col, nil, body, true)
	if err != nil {
		return nil, err
	}
	if err := validateIndexedRecord(col, rec); err != nil {
		return nil, err
	}
	if err := a.checkUniqueAuthEmail(ctx, col, rec, ""); err != nil {
		return nil, err
	}

	ok, err := ruleAllows(rule, actor.IsSuper(), &filter.Context{
		Record: rec,
		Auth:   actor.AuthMap(),
		Body:   body,
	})
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrForbidden
	}

	if err := a.st.CreateRecord(ctx, collectionID(col), rec, indexedFields(col)); err != nil {
		switch {
		case errors.Is(err, store.ErrConflict):
			return nil, &ValidationError{Fields: map[string]string{"id": "ID already exists."}}
		case errors.Is(err, store.ErrIndexValueTooLarge), errors.Is(err, store.ErrUnsupportedIndexValue):
			return nil, indexValidationError(err)
		default:
			return nil, err
		}
	}
	return applyFields(presentRecord(col, rec, actor, false), firstVal(q, "fields")), nil
}

func (a *App) UpdateRecord(ctx context.Context, col map[string]any, id string, body map[string]any, actor *Actor, q map[string][]string) (map[string]any, error) {
	existing, err := a.st.GetRecord(ctx, collectionID(col), id)
	if err != nil {
		return nil, err
	}

	rule := collectionRule(col, "updateRule")
	if rule == nil && !actor.IsSuper() {
		return nil, ErrForbidden
	}
	if rule != nil && *rule != "" {
		ok, err := ruleAllows(rule, actor.IsSuper(), &filter.Context{
			Record: existing,
			Auth:   actor.AuthMap(),
			Body:   body,
		})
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
	if err := validateIndexedRecord(col, rec); err != nil {
		return nil, err
	}
	if err := a.checkUniqueAuthEmail(ctx, col, rec, id); err != nil {
		return nil, err
	}

	if err := a.st.PutRecord(ctx, collectionID(col), existing, rec, indexedFields(col)); err != nil {
		switch {
		case errors.Is(err, store.ErrIndexValueTooLarge), errors.Is(err, store.ErrUnsupportedIndexValue):
			return nil, indexValidationError(err)
		case errors.Is(err, store.ErrNotFound):
			return nil, ErrNotFound
		default:
			return nil, err
		}
	}
	return applyFields(presentRecord(col, rec, actor, false), firstVal(q, "fields")), nil
}

func (a *App) DeleteRecord(ctx context.Context, col map[string]any, id string, actor *Actor) error {
	existing, err := a.st.GetRecord(ctx, collectionID(col), id)
	if err != nil {
		return err
	}

	rule := collectionRule(col, "deleteRule")
	if rule == nil && !actor.IsSuper() {
		return ErrForbidden
	}
	if rule != nil && *rule != "" {
		ok, err := ruleAllows(rule, actor.IsSuper(), &filter.Context{Record: existing, Auth: actor.AuthMap()})
		if err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
	}

	return a.st.DeleteRecord(ctx, collectionID(col), id, existing, indexedFields(col))
}
