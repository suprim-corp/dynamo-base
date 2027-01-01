package migrate

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"

	"github.com/suprim-corp/dynamo-base/internal/core"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

func (r *Runner) Status(ctx context.Context) ([]StatusRow, error) {
	files, err := LoadDir(r.Dir)
	if err != nil {
		return nil, err
	}
	metadata, err := r.Store.ListMigrationMetadata(ctx)
	if err != nil {
		return nil, err
	}
	byVersion := metadataByVersion(metadata)
	if err := validateChecksums(files, byVersion); err != nil {
		return nil, err
	}
	rows := make([]StatusRow, 0, len(files)+len(metadata))
	for _, f := range files {
		m, ok := byVersion[f.Migration.Version]
		row := StatusRow{Version: f.Migration.Version, Name: f.Migration.Name, Filename: f.Path, Checksum: f.Checksum, Status: "pending"}
		if ok {
			row.Status, row.Error, row.Drift = m.Status, m.Error, m.Checksum != f.Checksum
		}
		rows = append(rows, row)
		delete(byVersion, f.Migration.Version)
	}
	orphaned := make([]int64, 0, len(byVersion))
	for v := range byVersion {
		orphaned = append(orphaned, v)
	}
	sort.Slice(orphaned, func(i, j int) bool { return orphaned[i] < orphaned[j] })
	for _, v := range orphaned {
		m := byVersion[v]
		rows = append(rows, StatusRow{Version: v, Filename: m.Filename, Checksum: m.Checksum, Status: m.Status, Error: m.Error, Drift: true})
	}
	return rows, nil
}

func (r *Runner) Diff(ctx context.Context) ([]Change, error) {
	files, err := LoadDir(r.Dir)
	if err != nil {
		return nil, err
	}
	metadata, err := r.Store.ListMigrationMetadata(ctx)
	if err != nil {
		return nil, err
	}
	if err := validateChecksums(files, metadataByVersion(metadata)); err != nil {
		return nil, err
	}
	live, err := r.Store.ListCollections(ctx)
	if err != nil {
		return nil, err
	}
	actual := make(map[string]map[string]any)
	byName := make(map[string]string)
	for _, col := range live {
		if !boolValue(col["system"]) {
			id := stringValue(col["id"])
			actual[id] = col
			byName[stringValue(col["name"])] = id
		}
	}
	// Resolve operation identities against the live snapshot before comparing.
	desired := make(map[string]map[string]any)
	appliedDeleted := make(map[string]bool)
	metadataByVersion := metadataByVersion(metadata)
	for _, f := range files {
		migrationApplied := metadataByVersion[f.Migration.Version].Status == store.MigrationStatusApplied
		for _, op := range f.Migration.Operations {
			if op.Action == "delete" {
				id := op.ID
				if _, ok := actual[id]; !ok {
					id = byName[id]
				}
				if id == "" {
					for key, col := range desired {
						if key == op.ID || stringValue(col["name"]) == op.ID {
							id = key
							break
						}
					}
				}
				if id == "" {
					if migrationApplied {
						continue
					}
					return nil, errors.New("delete references missing collection " + op.ID)
				}
				delete(desired, id)
				if migrationApplied {
					appliedDeleted[id] = true
				}
				continue
			}
			col, e := decodeObject(op.Collection)
			if e != nil {
				return nil, e
			}
			col = migrationCollection(col)
			key := stringValue(col["id"])
			if key == "" {
				key = byName[stringValue(col["name"])]
			}
			if key == "" {
				key = stringValue(col["name"])
			}
			if stringValue(col["id"]) == "" {
				col["id"] = key
			}
			desired[key] = col
		}
	}
	var changes []Change
	for key := range actual {
		if appliedDeleted[key] {
			continue
		}
		if _, ok := desired[key]; !ok {
			changes = append(changes, Change{Collection: key, Kind: "removed", Destructive: true, Detail: "collection is not declared by migrations"})
		}
	}
	for key, col := range desired {
		old, ok := actual[key]
		if !ok {
			changes = append(changes, Change{Collection: key, Kind: "added", Detail: "collection is missing"})
			continue
		}
		oldCanonical, e := canonicalCollection(old)
		if e != nil {
			return nil, e
		}
		newCanonical, e := canonicalCollection(col)
		if e != nil {
			return nil, e
		}
		if oldCanonical == newCanonical {
			continue
		}
		destructive := destructiveCollectionChanges(old, col)
		for _, detail := range destructive {
			changes = append(changes, Change{Collection: key, Kind: "changed", Destructive: true, Detail: detail})
		}
		if len(destructive) == 0 {
			changes = append(changes, Change{Collection: key, Kind: "changed", Detail: "collection schema differs"})
		}
	}
	sort.Slice(changes, func(i, j int) bool {
		return changes[i].Collection < changes[j].Collection || (changes[i].Collection == changes[j].Collection && changes[i].Detail < changes[j].Detail)
	})
	return changes, nil
}

func decodeObject(raw []byte) (map[string]any, error) {
	var out map[string]any
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	if out == nil {
		return nil, errors.New("collection must be a JSON object")
	}
	return normalizeNumbers(out).(map[string]any), nil
}

var _ = core.ErrNotFound
