package core

import (
	"context"
	"errors"
	"regexp"
	"strings"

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

func (a *App) ListRecords(ctx context.Context, col map[string]any, actor *Actor, q map[string][]string) (ListResult, error) {
	filterExpr := firstVal(q, "filter")
	sortExpr := firstVal(q, "sort")

	if !actor.IsSuper() {
		for _, v := range []string{filterExpr, sortExpr} {
			if strings.Contains(v, "@collection.") || strings.Contains(v, "@request.") {
				return ListResult{}, &ForbiddenError{Message: "Only superusers can filter by @collection or @request fields."}
			}
		}
		exprs := filterExpr + " " + sortExpr
		for _, f := range collectionFields(col) {
			if !f.Hidden {
				continue
			}
			re := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(f.Name) + `\b`)
			if re.MatchString(exprs) {
				return ListResult{}, &ValidationError{Fields: map[string]string{"filter": "Unknown or invalid field."}}
			}
		}
	}

	if err := filter.Validate(filterExpr); err != nil {
		return ListResult{}, &ValidationError{Fields: map[string]string{"filter": err.Error()}}
	}
	if _, err := filter.ParseSort(sortExpr); err != nil {
		return ListResult{}, &ValidationError{Fields: map[string]string{"sort": err.Error()}}
	}
	params, err := parsePageParams(q)
	if err != nil {
		return ListResult{}, err
	}

	listRule := collectionRule(col, "listRule")
	if listRule == nil && !actor.IsSuper() {
		return ListResult{}, ErrForbidden
	}

	records, err := a.st.ListRecords(ctx, collectionID(col))
	if err != nil {
		return ListResult{}, err
	}

	qmap := queryMap(q)
	matched := make([]map[string]any, 0, len(records))
	for _, rec := range records {
		fctx := &filter.Context{Record: rec, Auth: actor.AuthMap(), Query: qmap}
		if listRule != nil && *listRule != "" {
			ok, err := filter.Match(*listRule, fctx)
			if err != nil {
				return ListResult{}, err
			}
			if !ok {
				continue
			}
		}
		if filterExpr != "" {
			ok, err := filter.Match(filterExpr, fctx)
			if err != nil {
				return ListResult{}, err
			}
			if !ok {
				continue
			}
		}
		matched = append(matched, rec)
	}

	if strings.TrimSpace(sortExpr) == "" {
		sortExpr = "created"
	}
	if err := filter.SortRecords(matched, sortExpr); err != nil {
		return ListResult{}, &ValidationError{Fields: map[string]string{"sort": err.Error()}}
	}

	pageItems, total, totalPages := slicePage(matched, params)
	if params.SkipTotal {
		total, totalPages = -1, -1
	}

	fieldsParam := firstVal(q, "fields")
	items := make([]map[string]any, 0, len(pageItems))
	for _, rec := range pageItems {
		items = append(items, applyFields(presentRecord(col, rec, actor, false), fieldsParam))
	}

	return ListResult{
		Page:       params.Page,
		PerPage:    params.PerPage,
		TotalItems: total,
		TotalPages: totalPages,
		Items:      items,
	}, nil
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

	if err := a.st.CreateRecord(ctx, collectionID(col), rec); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil, &ValidationError{Fields: map[string]string{"id": "ID already exists."}}
		}
		return nil, err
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
	if err := a.checkUniqueAuthEmail(ctx, col, rec, id); err != nil {
		return nil, err
	}

	if err := a.st.PutRecord(ctx, collectionID(col), rec); err != nil {
		return nil, err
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

	return a.st.DeleteRecord(ctx, collectionID(col), id)
}
