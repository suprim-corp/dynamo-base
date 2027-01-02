package core

import (
	"context"

	"github.com/suprim-corp/dynamo-base/internal/blobstore"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

// batchEffects collects the side effects of one batch attempt. Uploaded file
// keys are removed if the attempt fails; everything in afterCommit runs only
// once the batch transaction is stored.
type batchEffects struct {
	uploaded    []string
	afterCommit []func(context.Context)
	outerApp    *App
}

func (e *batchEffects) hookApp() *App {
	if e != nil && e.outerApp != nil {
		return e.outerApp
	}
	return nil
}
func (e *batchEffects) onCommit(fn func(context.Context)) {
	e.afterCommit = append(e.afterCommit, fn)
}

func (b *batchStore) CreateRecord(_ context.Context, cid string, rec map[string]any, index store.RecordIndex) error {
	id := strVal(rec, "id")
	if p, ok := b.lookup(cid, id); ok {
		if p.current != nil {
			return store.ErrConflict
		}
		p.current, p.index, p.rev = cloneMap(rec), index, b.nextRev()
		return nil
	}
	b.track(&pendingRecord{cid: cid, id: id, current: cloneMap(rec), index: index})
	return nil
}

func (b *batchStore) PutRecord(ctx context.Context, cid string, oldRec, rec map[string]any, index store.RecordIndex) error {
	return b.PutRecordIfRev(ctx, cid, oldRec, rec, index, "")
}

func (b *batchStore) PutRecordIfRev(_ context.Context, cid string, oldRec, rec map[string]any, index store.RecordIndex, expectedRev string) error {
	id := strVal(rec, "id")
	if p, ok := b.lookup(cid, id); ok {
		if p.current == nil {
			return store.ErrNotFound
		}
		if expectedRev != "" && expectedRev != p.rev {
			return store.ErrRecordModified
		}
		p.current, p.index, p.rev = cloneMap(rec), index, b.nextRev()
		return nil
	}
	b.track(&pendingRecord{
		cid: cid, id: id,
		stored: oldRec, storedRev: expectedRev,
		current: cloneMap(rec), index: index,
	})
	return nil
}

func (b *batchStore) DeleteRecord(ctx context.Context, cid, id string, oldRec map[string]any, index store.RecordIndex) error {
	return b.DeleteRecordIfRev(ctx, cid, id, oldRec, index, "")
}

func (b *batchStore) DeleteRecordIfRev(_ context.Context, cid, id string, oldRec map[string]any, index store.RecordIndex, expectedRev string) error {
	if p, ok := b.lookup(cid, id); ok {
		if expectedRev != "" && (p.current == nil || expectedRev != p.rev) {
			return store.ErrRecordModified
		}
		p.current, p.index, p.rev = nil, index, b.nextRev()
		return nil
	}
	b.track(&pendingRecord{cid: cid, id: id, stored: oldRec, storedRev: expectedRev, index: index})
	return nil
}

func (b *batchStore) DeleteAuthToken(_ context.Context, cid, rid, tokenType string) error {
	inner := b.Store
	b.effects.onCommit(func(ctx context.Context) { _ = inner.DeleteAuthToken(ctx, cid, rid, tokenType) })
	return nil
}

func (b *batchStore) DeleteOAuth2LinksForRecord(_ context.Context, cid, rid string) error {
	inner := b.Store
	b.effects.onCommit(func(ctx context.Context) { _ = inner.DeleteOAuth2LinksForRecord(ctx, cid, rid) })
	return nil
}

// batchBlobs uploads files immediately, remembering their keys for cleanup,
// and postpones deletions until the batch commits.
type batchBlobs struct {
	blobstore.Store
	effects *batchEffects
}

func (b *batchBlobs) Put(ctx context.Context, key string, data []byte, contentType string) error {
	if err := b.Store.Put(ctx, key, data, contentType); err != nil {
		return err
	}
	b.effects.uploaded = append(b.effects.uploaded, key)
	return nil
}

func (b *batchBlobs) Delete(_ context.Context, key string) error {
	inner := b.Store
	b.effects.onCommit(func(ctx context.Context) { _ = inner.Delete(ctx, key) })
	return nil
}

func (b *batchBlobs) DeletePrefix(_ context.Context, prefix string) error {
	inner := b.Store
	b.effects.onCommit(func(ctx context.Context) { _ = inner.DeletePrefix(ctx, prefix) })
	return nil
}

// syncAuthRecord updates realtime sessions of an auth record change, after
// the batch commits when running inside one.
func (a *App) syncAuthRecord(col map[string]any, action string, rec map[string]any) {
	if a.batch == nil {
		a.realtime.syncAuthRecord(col, action, rec)
		return
	}
	broker := a.realtime
	a.batch.onCommit(func(context.Context) { broker.syncAuthRecord(col, action, rec) })
}
