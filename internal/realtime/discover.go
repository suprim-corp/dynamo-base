package realtime

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/aws/smithy-go"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

func (c *Consumer) discover(ctx context.Context, initial bool) error {
	var shards []store.StreamShard
	deadline := time.Now().Add(initialShardTimeout)
	for {
		var err error
		shards, err = c.d.DescribeStreamShards(ctx)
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

	for _, shard := range shards {
		if _, exists := c.shards[shard.ID]; exists {
			continue
		}
		if shard.ParentID != "" {
			if _, active := c.shards[shard.ParentID]; active {
				continue
			}
		}
		checkpoint, err := c.d.GetStreamCheckpoint(ctx, c.instanceID, shard.ID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		trimHorizon := shard.ParentID != "" && checkpoint == ""
		iterator, err := c.d.StreamShardIterator(ctx, shard.ID, checkpoint, trimHorizon)
		if err != nil {
			return err
		}
		c.shards[shard.ID] = &shardCursor{iterator: iterator, checkpoint: checkpoint}
	}
	c.lastDiscovery = time.Now()
	return nil
}

func isStreamResetError(err error) bool {
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	switch apiErr.ErrorCode() {
	case "TrimmedDataAccessException", "ExpiredIteratorException":
		return true
	}
	return false
}

func (c *Consumer) resetShard(ctx context.Context, id string, trimHorizon bool) {
	st := c.shards[id]
	if st == nil {
		return
	}
	checkpoint := st.checkpoint
	if trimHorizon {
		checkpoint = ""
	}
	iterator, err := c.d.StreamShardIterator(ctx, id, checkpoint, trimHorizon)
	if err != nil {
		log.Printf("[realtime] reset iterator shard=%s: %v", id, err)
		return
	}
	st.iterator = iterator
	if trimHorizon {
		st.checkpoint = ""
	}
}
