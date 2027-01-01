package core

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/suprim-corp/dynamo-base/internal/filter"
)

const (
	maxExpandDepth   = 6
	maxViewRuleDepth = 32
)

type expandNode struct {
	children map[string]*expandNode
}

func newExpandNode() *expandNode {
	return &expandNode{children: map[string]*expandNode{}}
}

func parseExpand(expr string) (*expandNode, error) {
	root := newExpandNode()
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return root, nil
	}
	for _, path := range strings.Split(expr, ",") {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		parts := strings.Split(path, ".")
		if len(parts) > maxExpandDepth {
			return nil, &ValidationError{Fields: map[string]string{"expand": fmt.Sprintf("Max expand depth is %d.", maxExpandDepth)}}
		}
		node := root
		for _, part := range parts {
			if part == "" || !fieldNamePattern.MatchString(part) {
				return nil, &ValidationError{Fields: map[string]string{"expand": "Invalid expand field."}}
			}
			child, ok := node.children[part]
			if !ok {
				child = newExpandNode()
				node.children[part] = child
			}
			node = child
		}
	}
	return root, nil
}

func (a *App) validateExpandTree(ctx context.Context, col map[string]any, node *expandNode) error {
	resolver := newRelationResolver(a)
	return a.validateExpandTreeWithResolver(ctx, col, node, resolver)
}

func (a *App) validateExpandTreeWithResolver(ctx context.Context, col map[string]any, node *expandNode, resolver *relationResolver) error {
	for fieldName, child := range node.children {
		_, target, _, err := resolver.descriptor(ctx, col, fieldName)
		if err != nil {
			var verr *ValidationError
			if errors.As(err, &verr) {
				verr.Fields = map[string]string{"expand": verr.Fields["filter"]}
			}
			return err
		}
		if target == nil {
			return &ValidationError{Fields: map[string]string{"expand": fmt.Sprintf("Invalid expand field %q.", fieldName)}}
		}
		if len(child.children) > 0 {
			if err := a.validateExpandTreeWithResolver(ctx, target, child, resolver); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *App) expandTreeForQuery(ctx context.Context, col map[string]any, q map[string][]string) (*expandNode, error) {
	expr := firstVal(q, "expand")
	if strings.TrimSpace(expr) == "" {
		return nil, nil
	}
	tree, err := parseExpand(expr)
	if err != nil {
		return nil, err
	}
	if err := a.validateExpandTree(ctx, col, tree); err != nil {
		return nil, err
	}
	return tree, nil
}

func (a *App) presentRecordWithExpand(ctx context.Context, col, rec map[string]any, actor *Actor, isOwner bool, q map[string][]string) (map[string]any, error) {
	tree, err := a.expandTreeForQuery(ctx, col, q)
	if err != nil {
		return nil, err
	}
	return a.presentRecordParsed(ctx, col, rec, actor, isOwner, q, tree, newRelationResolver(a))
}

func (a *App) presentRecordsWithExpand(ctx context.Context, col map[string]any, records []map[string]any, actor *Actor, q map[string][]string) ([]map[string]any, error) {
	tree, err := a.expandTreeForQuery(ctx, col, q)
	if err != nil {
		return nil, err
	}
	resolver := newRelationResolver(a)
	items := make([]map[string]any, 0, len(records))
	for _, rec := range records {
		item, err := a.presentRecordParsed(ctx, col, rec, actor, false, q, tree, resolver)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func (a *App) presentRecordParsed(ctx context.Context, col, rec map[string]any, actor *Actor, isOwner bool, q map[string][]string, tree *expandNode, resolver *relationResolver) (map[string]any, error) {
	out := presentRecord(col, rec, actor, isOwner)
	if tree != nil && len(tree.children) > 0 {
		expanded, err := a.expandRecord(ctx, col, rec, tree, actor, resolver)
		if err != nil {
			return nil, err
		}
		if len(expanded) > 0 {
			out["expand"] = expanded
		}
	}
	return applyFields(out, firstVal(q, "fields")), nil
}

func (a *App) expandRecord(ctx context.Context, col, rec map[string]any, node *expandNode, actor *Actor, resolver *relationResolver) (map[string]any, error) {
	return a.expandRecordSeen(ctx, col, rec, node, actor, resolver, map[string]bool{}, 0)
}

func (a *App) expandRecordSeen(ctx context.Context, col, rec map[string]any, node *expandNode, actor *Actor, resolver *relationResolver, seen map[string]bool, depth int) (map[string]any, error) {
	if depth > maxExpandDepth {
		return nil, nil
	}
	out := map[string]any{}
	for fieldName, child := range node.children {
		field, target, back, err := resolver.descriptor(ctx, col, fieldName)
		if err != nil {
			return nil, err
		}
		if actor != nil && !actor.IsSuper() && field.Hidden {
			continue
		}
		if target == nil {
			continue
		}
		var related []map[string]any
		if back {
			related, _, _, _, err = resolver.relationRecords(ctx, col, rec, fieldName, actor, "expand")
		} else {
			ids := relationIDs(rec, fieldName)
			found, loadErr := resolver.records(ctx, collectionID(target), ids)
			err = loadErr
			for _, id := range ids {
				if item := found[id]; item != nil {
					related = append(related, item)
				}
			}
		}
		if err != nil {
			return nil, err
		}
		expandedList := make([]any, 0, len(related))
		for _, targetRec := range related {
			key := collectionID(target) + "/" + strVal(targetRec, "id")
			if seen[key] {
				continue
			}
			visible, err := a.actorCanViewRecord(ctx, target, targetRec, actor, resolver)
			if err != nil {
				return nil, err
			}
			if !visible {
				continue
			}
			seen[key] = true
			presented := presentRecord(target, targetRec, actor, false)
			if len(child.children) > 0 {
				nested, err := a.expandRecordSeen(ctx, target, targetRec, child, actor, resolver, seen, depth+1)
				if err != nil {
					return nil, err
				}
				if len(nested) > 0 {
					presented["expand"] = nested
				}
			}
			delete(seen, key)
			expandedList = append(expandedList, presented)
		}
		if len(expandedList) == 0 {
			continue
		}
		if !back && field.MaxSelect <= 1 {
			out[fieldName] = expandedList[0]
		} else {
			out[fieldName] = expandedList
		}
	}
	return out, nil
}

func (a *App) actorCanViewRecord(ctx context.Context, col, rec map[string]any, actor *Actor, resolver *relationResolver) (bool, error) {
	if actor.IsSuper() {
		return true, nil
	}
	rule := collectionRule(col, "viewRule")
	if rule == nil {
		return false, nil
	}
	if *rule == "" {
		return true, nil
	}
	key := collectionID(col) + "/" + strVal(rec, "id")
	entered, leave := resolver.enterViewRule(key)
	if !entered {
		return false, nil
	}
	defer leave()
	fctx := &filter.Context{Record: rec, Auth: actor.AuthMap()}
	// View rules use trusted raw relation records. Applying response visibility
	// here recursively re-enters mutually referencing view rules and can hide
	// RelationIDs that the rule needs to evaluate.
	if rels, ids, err := resolver.resolveWithIDs(ctx, col, rec, nil, false, *rule); err == nil {
		fctx.Relations = rels
		fctx.RelationIDs = ids
	}
	return filter.Match(*rule, fctx)
}
