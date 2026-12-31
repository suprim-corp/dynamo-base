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
		case "id", "created", "system", "indexGen", "indexSig", "indexBuildGen":
			continue
		case "type":
			if v != nil && strVal(patch, "type") != collectionType(existing) {
				return nil, &ValidationError{Fields: map[string]string{"type": "Collection type cannot be changed."}}
			}
			continue
		case "oauth2":
			if v == nil {
				merged[k] = nil
				continue
			}
			if _, ok := v.(map[string]any); !ok {
				merged[k] = v
				continue
			}
			merged[k] = mergeOAuth2Options(existing[k], v)
			continue
		case "authToken", "passwordAuth", "otp", "mfa":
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
	if err := a.validateRelationTargets(ctx, merged); err != nil {
		return nil, err
	}

	oldAuthSecret := authTokenSecret(existing)
	removedFiles := removedFileFieldNames(existing, merged)
	desiredSpecs := indexedFieldSpecs(merged)
	desiredSig := indexSignature(merged)
	pendingBuild := strVal(existing, "indexBuildGen") != ""
	staleIndexes := strVal(existing, "indexSig") != desiredSig
	if staleIndexes || pendingBuild {
		// Validate existing records against the new index encoding before
		// changing the schema. A failed validation leaves the schema untouched.
		if err := a.st.ValidateIndexes(ctx, collectionID(merged), desiredSpecs); err != nil {
			return nil, indexValidationError(err)
		}
		ready, _, err := a.rebuildIndexes(ctx, merged, oldName, desiredSig)
		if err != nil {
			if errors.Is(err, store.ErrConflict) {
				return nil, &ValidationError{Fields: map[string]string{"name": "The collection name is already in use."}}
			}
			return nil, indexValidationError(err)
		}
		if collectionIsAuth(ready) && authTokenSecret(ready) != oldAuthSecret {
			a.realtime.resetAuthForCollection(collectionID(ready))
		}
		a.cleanupRemovedFileFields(ctx, collectionID(ready), removedFiles)
		return presentCollection(ready), nil
	}

	if err := a.st.PutCollection(ctx, merged, oldName); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil, &ValidationError{Fields: map[string]string{"name": "The collection name is already in use."}}
		}
		return nil, err
	}
	if collectionIsAuth(merged) && authTokenSecret(merged) != oldAuthSecret {
		a.realtime.resetAuthForCollection(collectionID(merged))
	}
	a.cleanupRemovedFileFields(ctx, collectionID(merged), removedFiles)
	return presentCollection(merged), nil
}

// rebuildIndexes saves col with a fresh build generation, populates that
// generation, atomically switches the collection to it and then cleans up
// older generations. If the build fails, the collection keeps its previous
// active generation and a pending build marker, so queries scan and a retry
// (schema update or reindex) rebuilds instead of trusting partial indexes.
func (a *App) rebuildIndexes(ctx context.Context, col map[string]any, oldName, desiredSig string) (map[string]any, int, error) {
	target := genID()
	pending := cloneMap(col)
	pending["indexBuildGen"] = target
	if strVal(pending, "indexGen") == "" {
		pending["indexGen"] = "legacy"
	}
	if _, ok := pending["indexSig"]; !ok {
		pending["indexSig"] = indexSignature(pending)
	}
	if err := a.st.PutCollection(ctx, pending, oldName); err != nil {
		return nil, 0, err
	}
	// The first write may have renamed the collection and moved its name
	// alias, so the switch write must use the name now stored on the item.
	currentName := collectionName(pending)

	count, err := a.st.RebuildIndexes(ctx, collectionID(pending), target, indexedFieldSpecs(pending))
	if err != nil {
		return nil, count, err
	}

	ready := cloneMap(pending)
	ready["indexGen"] = target
	ready["indexSig"] = desiredSig
	delete(ready, "indexBuildGen")
	if err := a.st.PutCollection(ctx, ready, currentName); err != nil {
		return nil, count, err
	}
	_ = a.st.DeleteIndexGenerationsExcept(ctx, collectionID(ready), target)
	return ready, count, nil
}

// ReindexCollection rebuilds all index entries of a collection from its
// current records and schema.
func (a *App) ReindexCollection(ctx context.Context, idOrName string) (int, error) {
	col, err := a.st.GetCollection(ctx, idOrName)
	if err != nil {
		return 0, err
	}
	if err := a.st.ValidateIndexes(ctx, collectionID(col), indexedFieldSpecs(col)); err != nil {
		return 0, indexValidationError(err)
	}
	_, count, err := a.rebuildIndexes(ctx, col, collectionName(col), indexSignature(col))
	return count, err
}

func authTokenSecret(col map[string]any) string {
	if at, ok := col["authToken"].(map[string]any); ok {
		return strVal(at, "secret")
	}
	return ""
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
	refs, err := a.referencingCollections(ctx, col)
	if err != nil {
		return err
	}
	if len(refs) > 0 {
		return &ValidationError{Fields: map[string]string{
			"collection": "Collection is referenced by a relation field in " + collectionName(refs[0]) + ".",
		}}
	}
	cid := collectionID(col)
	if a.blobs != nil {
		records, err := a.st.ListRecordsConsistent(ctx, cid)
		if err != nil {
			return err
		}
		for _, rec := range records {
			deleted, err := a.deleteStoredRecord(ctx, &col, strVal(rec, "id"))
			if err != nil {
				return err
			}
			if deleted != nil {
				a.deleteRecordFiles(ctx, col, deleted)
			}
		}
	}
	if err := a.st.DeleteCollection(ctx, cid, collectionName(col)); err != nil {
		return err
	}
	_ = a.st.DeleteOAuth2LinksForCollection(ctx, cid)
	if a.blobs != nil {
		_ = a.blobs.DeletePrefix(ctx, collectionFilesPrefix(cid))
	}
	a.realtime.resetAuthForCollection(cid)
	return nil
}

func (a *App) TruncateCollection(ctx context.Context, idOrName string) error {
	col, err := a.st.GetCollection(ctx, idOrName)
	if err != nil {
		return err
	}
	records, err := a.st.ListRecordsConsistent(ctx, collectionID(col))
	if err != nil {
		return err
	}
	ids := map[string]bool{}
	for _, rec := range records {
		if id := strVal(rec, "id"); id != "" {
			ids[id] = true
		}
	}
	if err := a.executeCascade(ctx, col, ids); err != nil {
		return err
	}
	_ = a.st.DeleteOAuth2LinksForCollection(ctx, collectionID(col))
	if collectionIsAuth(col) {
		a.realtime.resetAuthForCollection(collectionID(col))
	}
	return nil
}
