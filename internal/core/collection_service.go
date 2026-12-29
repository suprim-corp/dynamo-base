package core

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/suprim-corp/dynamo-base/internal/filter"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

func (a *App) GetCollection(ctx context.Context, idOrName string) (map[string]any, error) {
	return a.st.GetCollection(ctx, idOrName)
}

func (a *App) ListCollections(ctx context.Context, q map[string][]string) (ListResult, error) {
	cols, err := a.st.ListCollections(ctx)
	if err != nil {
		return ListResult{}, err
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

	if err := a.st.CreateCollection(ctx, col); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil, &ValidationError{Fields: map[string]string{"name": "The collection name or id is already in use."}}
		}
		return nil, err
	}
	return col, nil
}

func (a *App) UpdateCollection(ctx context.Context, idOrName string, patch map[string]any) (map[string]any, error) {
	existing, err := a.st.GetCollection(ctx, idOrName)
	if err != nil {
		return nil, err
	}
	if patch == nil {
		patch = map[string]any{}
	}

	merged := cloneMap(existing)
	oldName := collectionName(existing)
	system := boolVal(existing, "system")

	for k, v := range patch {
		switch k {
		case "id", "created", "system":
			continue
		case "type":
			if v != nil && strVal(patch, "type") != collectionType(existing) {
				return nil, &ValidationError{Fields: map[string]string{"type": "Collection type cannot be changed."}}
			}
			continue
		case "authToken", "passwordAuth":
			oldNested, _ := existing[k].(map[string]any)
			newNested, _ := v.(map[string]any)
			nested := cloneMap(oldNested)
			for kk, vv := range newNested {
				nested[kk] = vv
			}
			merged[k] = nested
			continue
		}
		merged[k] = v
	}

	if system && collectionName(merged) != oldName {
		return nil, &ValidationError{Fields: map[string]string{"name": "System collection cannot be renamed."}}
	}
	merged["updated"] = nowString()

	if err := ensureSystemFields(merged); err != nil {
		return nil, &ValidationError{Fields: map[string]string{"fields": err.Error()}}
	}
	if collectionIsAuth(merged) {
		applyAuthDefaults(merged)
	}
	if err := validateCollection(merged); err != nil {
		return nil, err
	}

	oldIndexed := indexedFields(existing)
	newIndexed := indexedFields(merged)
	slices.Sort(oldIndexed)
	slices.Sort(newIndexed)
	indexesChanged := !slices.Equal(oldIndexed, newIndexed)
	if indexesChanged {
		// Validate all existing records before saving the new schema so an
		// unindexable value cannot leave the collection half-migrated.
		if err := a.st.ValidateIndexes(ctx, collectionID(merged), newIndexed); err != nil {
			return nil, indexValidationError(err)
		}
	}

	if err := a.st.PutCollection(ctx, merged, oldName); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil, &ValidationError{Fields: map[string]string{"name": "The collection name is already in use."}}
		}
		return nil, err
	}
	if indexesChanged {
		if _, err := a.st.RebuildIndexes(ctx, collectionID(merged), indexedFields(merged)); err != nil {
			return nil, indexValidationError(err)
		}
	}
	return merged, nil
}

// ReindexCollection rebuilds all index entries of a collection from its
// current records and schema.
func (a *App) ReindexCollection(ctx context.Context, idOrName string) (int, error) {
	col, err := a.st.GetCollection(ctx, idOrName)
	if err != nil {
		return 0, err
	}
	return a.st.RebuildIndexes(ctx, collectionID(col), indexedFields(col))
}

func indexValidationError(err error) error {
	if errors.Is(err, store.ErrIndexValueTooLarge) || errors.Is(err, store.ErrUnsupportedIndexValue) {
		return &ValidationError{Fields: map[string]string{"fields": "Cannot index existing records: " + err.Error()}}
	}
	return err
}

func (a *App) DeleteCollection(ctx context.Context, idOrName string) error {
	col, err := a.st.GetCollection(ctx, idOrName)
	if err != nil {
		return err
	}
	if boolVal(col, "system") {
		return ErrForbidden
	}
	return a.st.DeleteCollection(ctx, collectionID(col), collectionName(col))
}

func (a *App) TruncateCollection(ctx context.Context, idOrName string) error {
	col, err := a.st.GetCollection(ctx, idOrName)
	if err != nil {
		return err
	}
	return a.st.DeleteRecords(ctx, collectionID(col))
}
