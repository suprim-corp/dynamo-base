package core

import (
	"context"
	"errors"
	"strings"

	"github.com/suprim-corp/dynamo-base/internal/filter"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

func (a *App) GetCollection(ctx context.Context, idOrName string) (map[string]any, error) {
	return a.st.GetCollection(ctx, idOrName)
}

// PresentCollection returns the client-facing collection shape without
// internal index build metadata.
func PresentCollection(col map[string]any) map[string]any {
	return presentCollection(col)
}

func presentCollection(col map[string]any) map[string]any {
	out := cloneMap(col)
	delete(out, "indexGen")
	delete(out, "indexSig")
	delete(out, "indexBuildGen")
	if oauth2, ok := out["oauth2"].(map[string]any); ok {
		clean := cloneMap(oauth2)
		if rawProviders, ok := clean["providers"].([]any); ok {
			providers := make([]any, 0, len(rawProviders))
			for _, raw := range rawProviders {
				provider, ok := raw.(map[string]any)
				if !ok {
					providers = append(providers, raw)
					continue
				}
				provider = cloneMap(provider)
				delete(provider, "clientSecret")
				providers = append(providers, provider)
			}
			clean["providers"] = providers
		}
		out["oauth2"] = clean
	}
	return out
}

func (a *App) ListCollections(ctx context.Context, q map[string][]string) (ListResult, error) {
	cols, err := a.st.ListCollections(ctx)
	if err != nil {
		return ListResult{}, err
	}
	for i, col := range cols {
		cols[i] = presentCollection(col)
	}

	params, err := parsePageParams(q)
	if err != nil {
		return ListResult{}, err
	}

	filterExpr := firstVal(q, "filter")
	sortExpr := firstVal(q, "sort")
	if err := filter.Validate(filterExpr); err != nil {
		return ListResult{}, &ValidationError{Fields: map[string]string{"filter": err.Error()}}
	}

	matched := make([]map[string]any, 0, len(cols))
	for _, col := range cols {
		if filterExpr != "" {
			ok, err := filter.Match(filterExpr, &filter.Context{Record: col})
			if err != nil {
				return ListResult{}, err
			}
			if !ok {
				continue
			}
		}
		matched = append(matched, col)
	}

	if strings.TrimSpace(sortExpr) == "" {
		sortExpr = "created,name"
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
	for _, col := range pageItems {
		items = append(items, applyFields(col, fieldsParam))
	}

	return ListResult{
		Page:       params.Page,
		PerPage:    params.PerPage,
		TotalItems: total,
		TotalPages: totalPages,
		Items:      items,
	}, nil
}

func (a *App) CreateCollection(ctx context.Context, body map[string]any) (map[string]any, error) {
	if body == nil {
		body = map[string]any{}
	}
	col := cloneMap(body)

	if strVal(col, "type") == "" {
		col["type"] = CollectionTypeBase
	}
	if strVal(col, "id") == "" {
		col["id"] = genID()
	} else if !idPattern.MatchString(strVal(col, "id")) {
		return nil, &ValidationError{Fields: map[string]string{"id": "Invalid id format."}}
	}

	now := nowString()
	col["created"] = now
	col["updated"] = now
	col["system"] = false
	delete(col, "indexGen")
	delete(col, "indexSig")
	delete(col, "indexBuildGen")
	if _, ok := col["indexes"]; !ok {
		col["indexes"] = []any{}
	}
	for _, key := range ruleKeys {
		if _, ok := col[key]; !ok {
			col[key] = nil
		}
	}

	if err := ensureSystemFields(col); err != nil {
		return nil, &ValidationError{Fields: map[string]string{"fields": err.Error()}}
	}
	if collectionIsAuth(col) {
		applyAuthDefaults(col)
	}
	if err := validateCollection(col); err != nil {
		return nil, err
	}
	if err := a.validateRelationTargets(ctx, col); err != nil {
		return nil, err
	}
	col["indexGen"] = genID()
	col["indexSig"] = indexSignature(col)

	if err := a.st.CreateCollection(ctx, col); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil, &ValidationError{Fields: map[string]string{"name": "The collection name or id is already in use."}}
		}
		return nil, err
	}
	return presentCollection(col), nil
}
