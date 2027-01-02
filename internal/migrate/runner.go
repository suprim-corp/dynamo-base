package migrate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/core"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

type Runner struct {
	Store         store.Store
	App           *core.App
	Dir, Hostname string
	Lease         time.Duration
}

type StatusRow struct {
	Version                                 int64
	Name, Filename, Checksum, Status, Error string
	Drift                                   bool
}

func NewRunner(st store.Store, dir string) *Runner {
	host, _ := os.Hostname()
	return &Runner{Store: st, App: core.New(st), Dir: dir, Hostname: host, Lease: 2 * time.Minute}
}

// Apply takes the lease before reading durable migration state. This prevents
// a stale metadata snapshot from being used after another runner completes.
func (r *Runner) Apply(ctx context.Context, allowDestructive bool) error {
	files, err := LoadDir(r.Dir)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return nil
	}
	lock, err := r.Store.AcquireMigrationLock(ctx, "apply", files[0].Migration.Version, r.Hostname, r.Lease)
	if err != nil {
		return fmt.Errorf("acquire migration lock: %w", err)
	}
	defer func() { _ = r.Store.ReleaseMigrationLock(context.Background(), lock.Owner) }()

	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	lease := newLeaseHeartbeat(runCtx, r.Store, lock.Owner, r.Lease)
	defer lease.stop()

	metadata, err := r.Store.ListMigrationMetadata(runCtx)
	if err != nil {
		return err
	}
	byVersion := metadataByVersion(metadata)
	if err := validateChecksums(files, byVersion); err != nil {
		return err
	}
	// Preflight every operation against one consistent snapshot before the first
	// status write or collection mutation. The simulation is updated in order so
	// later migrations see earlier declared changes without touching DynamoDB.
	if err := r.preflightFiles(runCtx, files, byVersion, allowDestructive); err != nil {
		return err
	}
	for _, f := range files {
		if err := lease.check(runCtx); err != nil {
			return err
		}
		m, exists := byVersion[f.Migration.Version]
		if exists && m.Status == store.MigrationStatusApplied {
			continue
		}
		if err := r.applyMigration(runCtx, f, m, exists, allowDestructive, lease); err != nil {
			return err
		}
	}
	return lease.check(runCtx)
}

func metadataByVersion(metadata []store.MigrationMetadata) map[int64]store.MigrationMetadata {
	out := make(map[int64]store.MigrationMetadata, len(metadata))
	for _, m := range metadata {
		out[m.Version] = m
	}
	return out
}

func validateChecksums(files []File, metadata map[int64]store.MigrationMetadata) error {
	for _, f := range files {
		m, ok := metadata[f.Migration.Version]
		if !ok || m.Status == store.MigrationStatusFailed || m.Status == store.MigrationStatusApplying {
			continue
		}
		if m.Checksum != f.Checksum {
			return fmt.Errorf("migration %d checksum mismatch: recorded %s, file %s", f.Migration.Version, m.Checksum, f.Checksum)
		}
	}
	return nil
}

func (r *Runner) applyMigration(ctx context.Context, f File, m store.MigrationMetadata, exists bool, allowDestructive bool, lease *leaseHeartbeat) error {
	now := time.Now().UTC()
	expected := ""
	started := &now
	attempts := int64(1)
	if exists {
		expected, started, attempts = m.Status, m.StartedAt, m.Attempts+1
		if started == nil {
			started = &now
		}
	}
	applying := store.MigrationMetadata{Version: f.Migration.Version, Filename: f.Path, Checksum: f.Checksum, ChecksumAlgorithm: "sha256", Status: store.MigrationStatusApplying, Attempts: attempts, StartedAt: started, UpdatedAt: &now}
	if err := lease.check(ctx); err != nil {
		return err
	}
	if err := r.Store.PutMigrationStatus(ctx, applying, expected); err != nil {
		return fmt.Errorf("mark migration %d applying: %w", f.Migration.Version, err)
	}
	if err := r.applyFile(ctx, f, allowDestructive, lease); err != nil {
		failedNow := time.Now().UTC()
		failed := applying
		failed.Status, failed.UpdatedAt, failed.Error = store.MigrationStatusFailed, &failedNow, err.Error()
		_ = r.Store.PutMigrationStatus(context.Background(), failed, store.MigrationStatusApplying)
		return fmt.Errorf("migration %d (%s): %w", f.Migration.Version, f.Migration.Name, err)
	}
	appliedNow := time.Now().UTC()
	applied := applying
	applied.Status, applied.UpdatedAt, applied.AppliedAt = store.MigrationStatusApplied, &appliedNow, &appliedNow
	if err := lease.check(ctx); err != nil {
		return err
	}
	if err := r.Store.PutMigrationStatus(ctx, applied, store.MigrationStatusApplying); err != nil {
		return fmt.Errorf("mark migration %d applied: %w", f.Migration.Version, err)
	}
	return nil
}

func (r *Runner) applyFile(ctx context.Context, f File, allowDestructive bool, lease *leaseHeartbeat) error {
	for i, op := range f.Migration.Operations {
		if err := lease.check(ctx); err != nil {
			return err
		}
		switch op.Action {
		case "delete":
			if !allowDestructive {
				return fmt.Errorf("operation %d deletes collection %q; rerun with --allow-destructive", i, op.ID)
			}
			if err := r.App.DeleteCollection(ctx, op.ID); err != nil && !errors.Is(err, core.ErrNotFound) && !errors.Is(err, store.ErrNotFound) {
				return fmt.Errorf("operation %d deletes collection %q: %w", i, op.ID, err)
			}
		case "create", "update":
			desired, err := decodeObject(op.Collection)
			if err != nil {
				return fmt.Errorf("operation %d: %w", i, err)
			}
			current, err := r.resolveCollection(ctx, desired, op.Action)
			if err != nil {
				return fmt.Errorf("operation %d: %w", i, err)
			}
			desired = migrationCollection(desired)
			if current != nil {
				// Name-only declarations compare against the live identity.
				if stringValue(desired["id"]) == "" {
					desired["id"] = stringValue(current["id"])
				}
				canonicalOld, err := canonicalCollection(current)
				if err != nil {
					return fmt.Errorf("operation %d: %w", i, err)
				}
				canonicalNew, err := canonicalCollection(desired)
				if err != nil {
					return fmt.Errorf("operation %d: %w", i, err)
				}
				pending := stringValue(current["indexBuildGen"]) != ""
				if canonicalOld == canonicalNew && !pending {
					continue
				}
				if _, err := r.App.UpdateCollection(ctx, stringValue(current["id"]), desired); err != nil {
					return err
				}
			} else if _, err := r.App.CreateCollection(ctx, desired); err != nil {
				return err
			}
		default:
			return fmt.Errorf("operation %d has invalid action %q", i, op.Action)
		}
	}
	return nil
}

func (r *Runner) resolveCollection(ctx context.Context, desired map[string]any, action string) (map[string]any, error) {
	id, name := stringValue(desired["id"]), stringValue(desired["name"])
	if id == "" && name == "" {
		return nil, errors.New("collection requires id or name")
	}
	var current map[string]any
	var err error
	if id != "" {
		current, err = r.App.GetCollection(ctx, id)
		if err != nil && !errors.Is(err, core.ErrNotFound) {
			return nil, err
		}
		if errors.Is(err, core.ErrNotFound) {
			current, err = nil, nil
		}
	}
	if current == nil && name != "" {
		current, err = r.App.GetCollection(ctx, name)
		if err != nil && !errors.Is(err, core.ErrNotFound) {
			return nil, err
		}
		if errors.Is(err, core.ErrNotFound) {
			current, err = nil, nil
		}
	}
	if current != nil && id != "" && stringValue(current["id"]) != id {
		return nil, fmt.Errorf("id %q resolves to collection %q, not %q", id, stringValue(current["name"]), id)
	}
	if current != nil && name != "" && stringValue(current["name"]) != name {
		return nil, fmt.Errorf("collection id %q has name %q, not %q", stringValue(current["id"]), stringValue(current["name"]), name)
	}
	if action == "update" && current == nil {
		return nil, nil
	}
	return current, nil
}
