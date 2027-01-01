package core

import (
	"context"
	"errors"
	"strings"

	"github.com/suprim-corp/dynamo-base/internal/filter"
)

type relationResolver struct {
	app  *App
	cols map[string]map[string]any
	recs map[string]map[string]map[string]any
	back map[string][]backRelation
}

func newRelationResolver(app *App) *relationResolver {
	return &relationResolver{app: app, cols: map[string]map[string]any{}, recs: map[string]map[string]map[string]any{}, back: map[string][]backRelation{}}
}

func (a *App) ruleContext(ctx context.Context, col, rec map[string]any, actor *Actor, body map[string]any, rule string) *filter.Context {
	fctx := &filter.Context{Record: rec, Auth: actor.AuthMap(), Body: body}
	if rule != "" {
		resolver := newRelationResolver(a)
		if rels, ids, err := resolver.resolveWithIDs(ctx, col, rec, nil, false, rule); err == nil {
			fctx.Relations = rels
			fctx.RelationIDs = ids
		}
	}
	return fctx
}
func (r *relationResolver) contextFor(ctx context.Context, col, rec map[string]any, exprs ...string) (map[string]any, error) {
	rels, _, err := r.resolveWithIDs(ctx, col, rec, nil, false, exprs...)
	return rels, err
}
func (r *relationResolver) filterContextWithIDs(ctx context.Context, col, rec map[string]any, actor *Actor, exprs ...string) (map[string]any, map[string]any, error) {
	return r.resolveWithIDs(ctx, col, rec, actor, true, exprs...)
}

func (r *relationResolver) resolveWithIDs(ctx context.Context, col, rec map[string]any, actor *Actor, visible bool, exprs ...string) (map[string]any, map[string]any, error) {
	raw := map[string]any{}
	joined := strings.Join(exprs, " ")
	if err := r.captureDirectRelationIDs(ctx, col, rec, actor, visible, raw, joined); err != nil {
		return nil, nil, err
	}
	if !strings.Contains(joined, ".") {
		return nil, raw, nil
	}
	out := map[string]any{}
	for _, parts := range relationPathIdentifiers(joined) {
		resolved, err := r.resolvePath(ctx, col, rec, parts, actor, visible, raw)
		if err != nil {
			return nil, nil, err
		}
		for key, value := range resolved {
			mergeRelationValue(out, key, value)
		}
	}
	if len(out) == 0 {
		return nil, raw, nil
	}
	return out, raw, nil
}

func (r *relationResolver) captureDirectRelationIDs(ctx context.Context, col, rec map[string]any, actor *Actor, visible bool, raw map[string]any, expr string) error {
	for _, ident := range filter.Identifiers(expr) {
		if strings.HasPrefix(ident, "@") || strings.Contains(ident, ".") {
			continue
		}
		field, target, back, err := r.descriptor(ctx, col, ident)
		if err != nil {
			return err
		}
		if field.Name == "" || target == nil || field.Type != "relation" {
			continue
		}
		if visible && actor != nil && !actor.IsSuper() && field.Hidden {
			continue
		}
		if back {
			related, _, _, _, err := r.relationRecords(ctx, col, rec, ident, actor, "filter")
			if err != nil {
				return err
			}
			for _, item := range related {
				mergeRawRelationValue(raw, ident, strVal(item, "id"))
			}
		} else if value, exists := rec[ident]; exists {
			mergeRawRelationValue(raw, ident, value)
		}
	}
	return nil
}

func mergeRawRelationValue(dst map[string]any, key string, value any) {
	if value == nil {
		return
	}
	values := make([]any, 0)
	switch v := value.(type) {
	case []any:
		values = append(values, v...)
	case []string:
		for _, item := range v {
			values = append(values, item)
		}
	default:
		values = append(values, value)
	}
	if existing, ok := dst[key]; ok {
		merged := make([]any, 0)
		switch v := existing.(type) {
		case []any:
			merged = append(merged, v...)
		case []string:
			for _, item := range v {
				merged = append(merged, item)
			}
		default:
			merged = append(merged, existing)
		}
		dst[key] = append(merged, values...)
		return
	}
	if len(values) == 1 && !isRelationValueList(value) {
		dst[key] = values[0]
		return
	}
	dst[key] = values
}

func isRelationValueList(value any) bool {
	switch value.(type) {
	case []any, []string:
		return true
	default:
		return false
	}
}

func (r *relationResolver) resolvePath(ctx context.Context, col, rec map[string]any, parts []string, actor *Actor, visible bool, raw map[string]any, prefix ...string) (map[string]any, error) {
	if len(parts) < 2 {
		return nil, nil
	}
	if err := r.validatePath(ctx, col, parts, "filter"); err != nil {
		return nil, err
	}
	name := parts[0]
	field, target, back, err := r.descriptor(ctx, col, name)
	if err != nil {
		return nil, err
	}
	if visible && actor != nil && !actor.IsSuper() && field.Hidden {
		return nil, nil
	}
	related, target, field, _, err := r.relationRecords(ctx, col, rec, name, actor, "filter")
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	rawName := strings.Join(append(append([]string(nil), prefix...), name), ".")
	if back {
		for _, item := range related {
			mergeRawRelationValue(raw, rawName, strVal(item, "id"))
		}
	} else if rawValue, exists := rec[name]; exists {
		mergeRawRelationValue(raw, rawName, rawValue)
	}
	values := make([]any, 0, len(related))
	for _, item := range related {
		if visible {
			ok, err := r.app.actorCanViewRecord(ctx, target, item, actor, r)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
		}
		value := item
		if len(parts) == 2 {
			if terminal, ok := fieldByName(target, parts[1]); ok && terminal.Type == "relation" && (actor == nil || actor.IsSuper() || !visible || !terminal.Hidden) {
				if terminalValue, exists := item[parts[1]]; exists {
					mergeRawRelationValue(raw, strings.Join(append(append([]string(nil), prefix...), name, parts[1]), "."), terminalValue)
				}
			}
		}
		if visible {
			value = presentRecord(target, item, actor, false)
		}
		if len(parts) > 2 {
			nested, err := r.resolvePath(ctx, target, item, parts[1:], actor, visible, raw, append(append([]string(nil), prefix...), name)...)
			if err != nil {
				return nil, err
			}
			value = cloneRecord(value)
			for key, nestedValue := range nested {
				value[key] = nestedValue
			}
		}
		values = append(values, value)
	}
	if len(values) == 0 {
		return nil, nil
	}
	if field.MaxSelect <= 1 && !strings.Contains(name, "_via_") {
		return map[string]any{name: values[0]}, nil
	}
	return map[string]any{name: values}, nil
}

func (r *relationResolver) collection(ctx context.Context, id string) (map[string]any, error) {
	if col, ok := r.cols[id]; ok {
		return col, nil
	}
	col, err := r.app.st.GetCollection(ctx, id)
	if err != nil {
		return nil, err
	}
	r.cols[id] = col
	return col, nil
}
func (r *relationResolver) records(ctx context.Context, colID string, ids []string) (map[string]map[string]any, error) {
	cached := r.recs[colID]
	if cached == nil {
		cached = map[string]map[string]any{}
		r.recs[colID] = cached
	}
	missing := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, ok := cached[id]; !ok {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		loaded, err := r.app.st.GetRecords(ctx, colID, missing)
		if err != nil {
			return nil, err
		}
		for _, id := range missing {
			cached[id] = loaded[id]
		}
	}
	out := make(map[string]map[string]any, len(ids))
	for _, id := range ids {
		if rec := cached[id]; rec != nil {
			out[id] = rec
		}
	}
	return out, nil
}
