package realtime

import (
	"context"
	"errors"
	"log"
	"sort"
	"time"

	"github.com/aws/smithy-go"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

func (c *Consumer) discover(ctx context.Context, initial bool) error {
	fresh := initial && c.scopeFresh
	var shards []store.StreamShard
	deadline := time.Now().Add(initialShardTimeout)
	for {
		arn, err := c.d.StreamARN(ctx)
		if err == nil {
			if c.streamARN != "" && c.streamARN != arn {
				c.resetForStreamChange()
			}
			c.streamARN = arn
			shards, err = c.d.DescribeStreamShards(ctx)
		}
		if err == nil && (len(shards) > 0 || !initial) {
			break
		}
		if !initial && err != nil {
			return err
		}
		if time.Now().After(deadline) {
			if err != nil {
				return err
			}
			return errors.New("stream has no shards yet")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}

	sortShardsParentFirst(shards)
	for _, shard := range shards {
		if _, active := c.shards[shard.ID]; active {
			continue
		}
		if _, done := c.finished[shard.ID]; done {
			continue
		}
		if shard.ParentID != "" {
			if _, parentActive := c.shards[shard.ParentID]; parentActive {
				continue
			}
		}
		checkpoint, checkpointUpdated, err := c.d.GetStreamCheckpointState(ctx, c.instanceID, shard.ID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		_, parentFollowed := c.followed[shard.ParentID]
		iterator, checkpoint, minCreatedAt, skip, err := openShardIterator(
			ctx, shard, checkpoint, parentFollowed, fresh, c.cutoffFor(checkpointUpdated), c.d.StreamShardIterator,
		)
		if err != nil {
			return err
		}
		if skip {
			c.finished[shard.ID] = struct{}{}
			continue
		}
		c.shards[shard.ID] = &shardCursor{
			iterator:     iterator,
			checkpoint:   checkpoint,
			checkpointAt: checkpointUpdated,
			minCreatedAt: minCreatedAt,
		}
		c.followed[shard.ID] = struct{}{}
	}
	c.lastDiscovery = time.Now()
	return nil
}

type shardIteratorFunc func(ctx context.Context, shardID, sequence string, start store.StreamStart) (string, error)

// openShardIterator creates an iterator for a discovered shard. A sequence
// that has already fallen out of the 24h retention window (old checkpoint or
// stale child starting sequence) makes GetShardIterator throw
// TrimmedDataAccessException; fall back to TRIM_HORIZON for that shard so
// discovery continues instead of aborting startup.
func openShardIterator(
	ctx context.Context,
	shard store.StreamShard,
	checkpoint string,
	parentFollowed bool,
	fresh bool,
	trimCutoff time.Time,
	get shardIteratorFunc,
) (string, string, time.Time, bool, error) {
	start, seq, skip := decideShardStart(shard, checkpoint, parentFollowed, fresh)
	if skip {
		return "", checkpoint, time.Time{}, true, nil
	}
	iterator, err := get(ctx, shard.ID, seq, start)
	if err != nil && isTrimmedAccessError(err) && start != store.StreamStartTrimHorizon {
		log.Printf("[realtime] trimmed sequence for shard %s; falling back to TRIM_HORIZON: %v", shard.ID, err)
		start = store.StreamStartTrimHorizon
		iterator, err = get(ctx, shard.ID, "", store.StreamStartTrimHorizon)
		if err == nil {
			checkpoint = ""
		}
	}
	if err != nil {
		return "", checkpoint, time.Time{}, false, err
	}
	var minCreatedAt time.Time
	if start == store.StreamStartTrimHorizon {
		minCreatedAt = trimCutoff
	}
	return iterator, checkpoint, minCreatedAt, false, nil
}

// decideShardStart chooses how a shard should be opened. It returns skip=true
// only for a historical closed shard this consumer never followed.
func decideShardStart(shard store.StreamShard, checkpoint string, parentFollowed, fresh bool) (store.StreamStart, string, bool) {
	if checkpoint != "" {
		return store.StreamStartAfterSequence, checkpoint, false
	}
	if parentFollowed {
		if shard.StartingSequenceNumber != "" {
			return store.StreamStartAtSequence, shard.StartingSequenceNumber, false
		}
		return store.StreamStartTrimHorizon, "", false
	}
	if shard.Closed() {
		if fresh {
			return "", "", true
		}
		return store.StreamStartTrimHorizon, "", false
	}
	if fresh {
		return store.StreamStartLatest, "", false
	}
	// Existing scope restarting: an unseen shard may contain records written
	// while this instance was down, so start from the horizon and filter with
	// the persisted scope start time in pollShard.
	return store.StreamStartTrimHorizon, "", false
}

func sortShardsParentFirst(shards []store.StreamShard) {
	byID := make(map[string]store.StreamShard, len(shards))
	for _, shard := range shards {
		byID[shard.ID] = shard
	}
	depth := func(shard store.StreamShard) int {
		n := 0
		parent := shard.ParentID
		for parent != "" && n < len(shards) {
			p, ok := byID[parent]
			if !ok {
				break
			}
			n++
			parent = p.ParentID
		}
		return n
	}
	sort.SliceStable(shards, func(i, j int) bool {
		return depth(shards[i]) < depth(shards[j])
	})
}

func (c *Consumer) resetForStreamChange() {
	c.shards = map[string]*shardCursor{}
	c.finished = map[string]struct{}{}
	c.followed = map[string]struct{}{}
	c.seen = map[string]struct{}{}
	c.seenOrder = nil
}

func streamAPIErrorCode(err error) string {
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		return ""
	}
	return apiErr.ErrorCode()
}

func isExpiredIteratorError(err error) bool {
	return streamAPIErrorCode(err) == "ExpiredIteratorException"
}

func isTrimmedAccessError(err error) bool {
	return streamAPIErrorCode(err) == "TrimmedDataAccessException"
}

func (c *Consumer) resetShard(ctx context.Context, id string, trimHorizon bool) {
	st := c.shards[id]
	if st == nil {
		return
	}
	start := store.StreamStartLatest
	seq := ""
	if trimHorizon {
		start = store.StreamStartTrimHorizon
	} else if st.checkpoint != "" {
		start = store.StreamStartAfterSequence
		seq = st.checkpoint
	}
	iterator, err := c.d.StreamShardIterator(ctx, id, seq, start)
	if err != nil {
		log.Printf("[realtime] reset iterator shard=%s: %v", id, err)
		return
	}
	st.iterator = iterator
	if trimHorizon {
		st.minCreatedAt = c.cutoffFor(st.checkpointAt)
		st.checkpoint = ""
	} else {
		st.minCreatedAt = time.Time{}
	}
}
