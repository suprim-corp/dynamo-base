package core

import (
	"context"
	"sort"
	"strconv"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

// batchStore is the store view of one batch attempt. Reads include the record
// writes of earlier requests in the same batch; record writes stay in memory
// until the batch commits them in a single transaction. Records the batch
// only reads are not locked; every written record carries the rev it was read
// with, so a concurrent change aborts the commit.
type batchStore struct {
	store.Store
	effects *batchEffects
	pending map[string]*pendingRecord
	order   []*pendingRecord
	request int
	revSeq  int
	// cols pins each collection to the version first read in the attempt so
	// every write of a collection is planned against one index state.
	cols map[string]map[string]any
}

// pendingRecord is the batch state of one record. stored is the record in
// the table before the batch (nil when the batch created it); current is the
// record after the batch (nil when the batch deleted it).
type pendingRecord struct {
	cid       string
	id        string
	stored    map[string]any
	storedRev string
	current   map[string]any
	index     store.RecordIndex
	request   int
	rev       string
}

func newBatchStore(inner store.Store, effects *batchEffects) *batchStore {
	return &batchStore{
		Store:   inner,
		effects: effects,
		pending: map[string]*pendingRecord{},
		cols:    map[string]map[string]any{},
	}
}

func (b *batchStore) GetCollection(ctx context.Context, idOrName string) (map[string]any, error) {
	if col, ok := b.cols[idOrName]; ok {
		return col, nil
	}
	col, err := b.Store.GetCollection(ctx, idOrName)
	if err != nil {
		return nil, err
	}
	if cached, ok := b.cols[collectionID(col)]; ok {
		col = cached
	}
	b.cols[collectionID(col)] = col
	b.cols[collectionName(col)] = col
	return col, nil
}

func (b *batchStore) ListCollections(ctx context.Context) ([]map[string]any, error) {
	cols, err := b.Store.ListCollections(ctx)
	if err != nil {
		return nil, err
	}
	for i, col := range cols {
		if cached, ok := b.cols[collectionID(col)]; ok {
			cols[i] = cached
			continue
		}
		b.cols[collectionID(col)] = col
		b.cols[collectionName(col)] = col
	}
	return cols, nil
}

func (b *batchStore) lookup(cid, id string) (*pendingRecord, bool) {
	p, ok := b.pending[cid+"#"+id]
	return p, ok
}

func (b *batchStore) nextRev() string {
	b.revSeq++
	return "batch-" + strconv.Itoa(b.revSeq)
}

func (b *batchStore) track(p *pendingRecord) {
	p.request = b.request
	p.rev = b.nextRev()
	b.pending[p.cid+"#"+p.id] = p
	b.order = append(b.order, p)
}

func (b *batchStore) GetRecord(ctx context.Context, cid, id string) (map[string]any, error) {
	rec, _, err := b.GetRecordWithRev(ctx, cid, id)
	return rec, err
}

func (b *batchStore) GetRecordWithRev(ctx context.Context, cid, id string) (map[string]any, string, error) {
	if p, ok := b.lookup(cid, id); ok {
		if p.current == nil {
			return nil, "", store.ErrNotFound
		}
		return cloneMap(p.current), p.rev, nil
	}
	return b.Store.GetRecordWithRev(ctx, cid, id)
}

func (b *batchStore) GetRecords(ctx context.Context, cid string, ids []string) (map[string]map[string]any, error) {
	out := make(map[string]map[string]any, len(ids))
	missing := make([]string, 0, len(ids))
	for _, id := range ids {
		p, ok := b.lookup(cid, id)
		if !ok {
			missing = append(missing, id)
			continue
		}
		if p.current != nil {
			out[id] = cloneMap(p.current)
		}
	}
	if len(missing) == 0 {
		return out, nil
	}
	found, err := b.Store.GetRecords(ctx, cid, missing)
	if err != nil {
		return nil, err
	}
	for id, rec := range found {
		out[id] = rec
	}
	return out, nil
}

func (b *batchStore) ListRecords(ctx context.Context, cid string) ([]map[string]any, error) {
	stored, err := b.Store.ListRecords(ctx, cid)
	if err != nil {
		return nil, err
	}
	return b.mergeList(cid, stored), nil
}

func (b *batchStore) ListRecordsConsistent(ctx context.Context, cid string) ([]map[string]any, error) {
	stored, err := b.Store.ListRecordsConsistent(ctx, cid)
	if err != nil {
		return nil, err
	}
	return b.mergeList(cid, stored), nil
}

// QueryRecords returns a superset of the matching records: stored candidates
// the batch has not written, plus every record the batch wrote in the
// collection on the first page. Batch callers re-check each candidate.
func (b *batchStore) QueryRecords(ctx context.Context, q store.RecordQuery) (store.CandidateBatch, error) {
	res, err := b.Store.QueryRecords(ctx, q)
	if err != nil {
		return store.CandidateBatch{}, err
	}
	items := make([]store.QueryCandidate, 0, len(res.Items))
	for _, cand := range res.Items {
		if _, ok := b.lookup(q.CollectionID, strVal(cand.Record, "id")); !ok {
			items = append(items, cand)
		}
	}
	if q.Cursor == "" {
		for _, p := range b.order {
			if p.cid == q.CollectionID && p.current != nil {
				items = append(items, store.QueryCandidate{Record: cloneMap(p.current)})
			}
		}
	}
	res.Items = items
	return res, nil
}

func (b *batchStore) mergeList(cid string, stored []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(stored))
	for _, rec := range stored {
		if _, ok := b.lookup(cid, strVal(rec, "id")); !ok {
			out = append(out, rec)
		}
	}
	for _, p := range b.order {
		if p.cid == cid && p.current != nil {
			out = append(out, cloneMap(p.current))
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		ci, cj := strVal(out[i], "created"), strVal(out[j], "created")
		if ci != cj {
			return ci < cj
		}
		return strVal(out[i], "id") < strVal(out[j], "id")
	})
	return out
}

// writes returns the net record changes of the batch in first-touch order,
// with the index of the request that first wrote each record.
func (b *batchStore) writes() ([]store.RecordWrite, []int) {
	writes := make([]store.RecordWrite, 0, len(b.order))
	requests := make([]int, 0, len(b.order))
	for _, p := range b.order {
		w := store.RecordWrite{CollectionID: p.cid, RecordID: p.id, Index: p.index}
		switch {
		case p.stored == nil && p.current == nil:
			continue
		case p.stored == nil:
			w.Op, w.New = store.RecordCreate, p.current
		case p.current == nil:
			w.Op, w.Old, w.ExpectedRev = store.RecordDelete, p.stored, p.storedRev
		default:
			w.Op, w.Old, w.New, w.ExpectedRev = store.RecordPut, p.stored, p.current, p.storedRev
		}
		writes = append(writes, w)
		requests = append(requests, p.request)
	}
	return writes, requests
}
