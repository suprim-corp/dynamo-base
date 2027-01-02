package migrate

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/suprim-corp/dynamo-base/internal/core"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

func (r *Runner) preflightFiles(ctx context.Context, files []File, metadata map[int64]store.MigrationMetadata, allowDestructive bool) error {
	live, err := r.Store.ListCollections(ctx)
	if err != nil {
		return err
	}
	state := make(map[string]map[string]any, len(live))
	for _, col := range live {
		if !boolValue(col["system"]) {
			state[stringValue(col["id"])] = cloneValue(col).(map[string]any)
		}
	}
	for _, f := range files {
		if m, ok := metadata[f.Migration.Version]; ok && m.Status == store.MigrationStatusApplied {
			continue
		}
		for i, op := range f.Migration.Operations {
			switch op.Action {
			case "delete":
				if !allowDestructive {
					return fmt.Errorf("operation %d deletes collection %q; rerun with --allow-destructive", i, op.ID)
				}
				for id, col := range state {
					if id == op.ID || stringValue(col["name"]) == op.ID {
						delete(state, id)
						break
					}
				}
			case "create", "update":
				desired, decodeErr := decodeObject(op.Collection)
				if decodeErr != nil {
					return fmt.Errorf("operation %d: %w", i, decodeErr)
				}
				current, resolveErr := r.resolveFromState(state, desired, op.Action)
				if resolveErr != nil {
					return fmt.Errorf("operation %d: %w", i, resolveErr)
				}
				normalized := migrationCollection(desired)
				if current != nil {
					if stringValue(normalized["id"]) == "" {
						normalized["id"] = stringValue(current["id"])
					}
					oldCanonical, e := canonicalCollection(current)
					if e != nil {
						return fmt.Errorf("operation %d: %w", i, e)
					}
					newCanonical, e := canonicalCollection(normalized)
					if e != nil {
						return fmt.Errorf("operation %d: %w", i, e)
					}
					if oldCanonical != newCanonical {
						changes := destructiveCollectionChanges(current, normalized)
						if !allowDestructive && len(changes) > 0 {
							return fmt.Errorf("operation %d changes schema destructively: %s; rerun with --allow-destructive", i, strings.Join(changes, ", "))
						}
					}
					updated := cloneValue(current).(map[string]any)
					for key, value := range normalized {
						updated[key] = value
					}
					state[stringValue(current["id"])] = updated
				} else if op.Action == "update" {
					return fmt.Errorf("operation %d updates missing collection", i)
				} else {
					key := stringValue(normalized["id"])
					if key == "" {
						key = stringValue(normalized["name"])
					}
					state[key] = normalized
				}
			default:
				return fmt.Errorf("operation %d has invalid action %q", i, op.Action)
			}
		}
	}
	return nil
}

func (r *Runner) resolveFromState(state map[string]map[string]any, desired map[string]any, action string) (map[string]any, error) {
	id, name := stringValue(desired["id"]), stringValue(desired["name"])
	if id == "" && name == "" {
		return nil, errors.New("collection requires id or name")
	}
	var byID, byName map[string]any
	if id != "" {
		byID = state[id]
	}
	if name != "" {
		for _, col := range state {
			if stringValue(col["name"]) == name {
				byName = col
				break
			}
		}
	}
	if byID != nil && byName != nil && stringValue(byID["id"]) != stringValue(byName["id"]) {
		return nil, fmt.Errorf("id %q and name %q resolve to different collections", id, name)
	}
	if byID == nil && id != "" && byName != nil {
		return nil, fmt.Errorf("collection name %q resolves to id %q, not %q", name, stringValue(byName["id"]), id)
	}
	current := byID
	if current == nil && id == "" {
		current = byName
	}
	if current == nil && action == "update" {
		return nil, nil
	}
	return current, nil
}

var _ = core.ErrNotFound
