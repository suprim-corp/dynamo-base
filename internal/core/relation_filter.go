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
	raw  map[string]any
}

func newRelationResolver(app *App) *relationResolver {
	return &relationResolver{app: app, cols: map[string]map[string]any{}, recs: map[string]map[string]map[string]any{}, back: map[string][]backRelation{}, raw: map[string]any{}}
}

func cloneRelationValues(values map[string]any) map[string]any {
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]any, len(values))
	for key, value := range values {
		switch v := value.(type) {
		case []any:
			out[key] = append([]any(nil), v...)
		case []string:
			out[key] = append([]string(nil), v...)
		default:
			out[key] = value
		}
	}
	return out
}
func (a *App) ruleContext(ctx context.Context, col, rec map[string]any, actor *Actor, body map[string]any, rule string) *filter.Context {
	fctx := &filter.Context{Record: rec, Auth: actor.AuthMap(), Body: body}
	if rule != "" {
		resolver := newRelationResolver(a)
		if rels, err := resolver.contextFor(ctx, col, rec, rule); err == nil {
			fctx.Relations = rels
			fctx.RelationIDs = cloneRelationValues(resolver.raw)
		}
	}
	return fctx
}
func (r *relationResolver) contextFor(ctx context.Context, col, rec map[string]any, exprs ...string) (map[string]any, error) {
	return r.resolve(ctx, col, rec, nil, false, exprs...)
}
func (r *relationResolver) filterContextFor(ctx context.Context, col, rec map[string]any, actor *Actor, exprs ...string) (map[string]any, error) {
	return r.resolve(ctx, col, rec, actor, true, exprs...)
}

func (r *relationResolver) resolve(ctx context.Context, col, rec map[string]any, actor *Actor, visible bool, exprs ...string) (map[string]any, error) {
	r.raw = map[string]any{}
	joined := strings.Join(exprs, " ")
	r.captureDirectRelationIDs(ctx, col, rec, joined)
	if !strings.Contains(joined, ".") {
		return nil, nil
	}
	out := map[string]any{}
	for _, parts := range relationPathIdentifiers(joined) {
		resolved, err := r.resolvePath(ctx, col, rec, parts, actor, visible)
		if err != nil {
			return nil, err
		}
		for key, value := range resolved {
			mergeRelationValue(out, key, value)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func (r *relationResolver) captureDirectRelationIDs(_ context.Context, col, rec map[string]any, expr string) {
	for _, ident := range filter.Identifiers(expr) {
		if strings.HasPrefix(ident, "@") || strings.Contains(ident, ".") {
			continue
		}
		field, ok := fieldByName(col, ident)
		if !ok || field.Type != "relation" {
			continue
		}
		if raw, exists := rec[ident]; exists {
			r.raw[ident] = raw
		}
	}
}

func (r *relationResolver) resolvePath(ctx context.Context, col, rec map[string]any, parts []string, actor *Actor, visible bool, prefix ...string) (map[string]any, error) {
	if len(parts) < 2 {
		return nil, nil
	}
	if err := r.validatePath(ctx, col, parts, "filter"); err != nil {
		return nil, err
	}
	name := parts[0]
	field, target, _, err := r.descriptor(ctx, col, name)
	if raw, ok := rec[name]; ok {
		rawName := name
		if len(prefix) > 0 {
			rawName = prefix[0] + "." + name
		}
		r.raw[rawName] = raw
	}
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
			if terminal, ok := fieldByName(target, parts[1]); ok && terminal.Type == "relation" {
				if raw, exists := item[parts[1]]; exists {
					r.raw[name+"."+parts[1]] = raw
				}
			}
		}
		if visible {
			value = presentRecord(target, item, actor, false)
		}
		if len(parts) > 2 {
			nested, err := r.resolvePath(ctx, target, item, parts[1:], actor, visible, name)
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
