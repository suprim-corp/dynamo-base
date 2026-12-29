// Package realtime consumes DynamoDB Streams and forwards record changes.
package realtime

import (
	"context"
	"errors"
	"log"
	"sort"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

const (
	defaultPollInterval     = 500 * time.Millisecond
	defaultDiscoverInterval = 5 * time.Second
	initialShardTimeout     = 15 * time.Second
	maxSeenEvents           = 2048
)

// Publisher receives decoded record changes. action is create/update/delete.
type Publisher func(ctx context.Context, action, collectionID string, record map[string]any) error

// Option configures a Consumer.
type Option func(*Consumer)

// WithPollInterval sets how often each shard is polled.
func WithPollInterval(d time.Duration) Option {
	return func(c *Consumer) {
		if d > 0 {
			c.pollEvery = d
		}
	}
}

// WithInstanceID scopes checkpoints to this process so multiple API instances
// can consume the same stream independently. Empty keeps "default".
func WithInstanceID(id string) Option {
	return func(c *Consumer) {
		if id != "" {
			c.instanceID = id
		}
	}
}

type shardCursor struct {
	iterator   string
	checkpoint string
}

// Consumer reads a DynamoDB stream and publishes record-level changes.
type Consumer struct {
	d             *store.Dynamo
	publish       Publisher
	pollEvery     time.Duration
	discoverEvery time.Duration
	instanceID    string
	shards        map[string]*shardCursor
	finished      map[string]struct{}
	followed      map[string]struct{}
	streamARN     string
	lastDiscovery time.Time
	seen          map[string]struct{}
	seenOrder     []string
}

// NewConsumer initializes shard iterators and returns a ready consumer.
func NewConsumer(ctx context.Context, d *store.Dynamo, publish Publisher, opts ...Option) (*Consumer, error) {
	c := &Consumer{
		d:             d,
		publish:       publish,
		pollEvery:     defaultPollInterval,
		discoverEvery: defaultDiscoverInterval,
		instanceID:    "default",
		shards:        map[string]*shardCursor{},
		finished:      map[string]struct{}{},
		followed:      map[string]struct{}{},
		seen:          map[string]struct{}{},
	}
	for _, opt := range opts {
		opt(c)
	}
	if len(c.instanceID) > 200 {
		return nil, errors.New("realtime instance id is too long")
	}
	if _, err := d.StreamARN(ctx); err != nil {
		return nil, err
	}
	if err := c.discover(ctx, true); err != nil {
		return nil, err
	}
	return c, nil
}

// Run polls the stream until ctx is cancelled.
func (c *Consumer) Run(ctx context.Context) error {
	ticker := time.NewTicker(c.pollEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if err := c.pollOnce(ctx); err != nil && ctx.Err() == nil {
				log.Printf("[realtime] poll error: %v", err)
			}
			if time.Since(c.lastDiscovery) >= c.discoverEvery {
				if err := c.discover(ctx, false); err != nil && ctx.Err() == nil {
					log.Printf("[realtime] shard discovery error: %v", err)
				}
			}
		}
	}
}

func (c *Consumer) pollOnce(ctx context.Context) error {
	ids := make([]string, 0, len(c.shards))
	for id := range c.shards {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if err := c.pollShard(ctx, id); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			switch {
			case isExpiredIteratorError(err):
				c.resetShard(ctx, id, false)
				return nil
			case isTrimmedAccessError(err):
				c.resetShard(ctx, id, true)
				return nil
			default:
				return err
			}
		}
	}
	return nil
}

func (c *Consumer) pollShard(ctx context.Context, id string) error {
	st := c.shards[id]
	if st == nil || st.iterator == "" {
		return nil
	}
	records, next, err := c.d.GetStreamRecords(ctx, st.iterator)
	if err != nil {
		return err
	}
	lastSeq := ""
	for _, rec := range records {
		action, record, ok := streamAction(rec)
		if !ok {
			continue
		}
		if _, seen := c.seen[rec.EventID]; seen {
			lastSeq = rec.SequenceNumber
			continue
		}
		if err := c.publish(ctx, action, rec.CollectionID, record); err != nil &&
			!errors.Is(err, store.ErrNotFound) {
			return err
		}
		c.markSeen(rec.EventID)
		lastSeq = rec.SequenceNumber
	}
	if lastSeq != "" && lastSeq != st.checkpoint {
		if err := c.d.PutStreamCheckpoint(ctx, c.instanceID, id, lastSeq); err != nil {
			if ctx.Err() == nil {
				log.Printf("[realtime] save checkpoint shard=%s: %v", id, err)
			}
		} else {
			st.checkpoint = lastSeq
		}
	}
	if next == "" {
		delete(c.shards, id)
		c.finished[id] = struct{}{}
		return nil
	}
	st.iterator = next
	return nil
}

func (c *Consumer) markSeen(eventID string) {
	if eventID == "" {
		return
	}
	if _, exists := c.seen[eventID]; exists {
		return
	}
	c.seen[eventID] = struct{}{}
	c.seenOrder = append(c.seenOrder, eventID)
	if len(c.seenOrder) > maxSeenEvents {
		oldest := c.seenOrder[0]
		c.seenOrder = c.seenOrder[1:]
		delete(c.seen, oldest)
	}
}

func streamAction(rec store.StreamRecord) (string, map[string]any, bool) {
	switch rec.EventName {
	case "INSERT":
		return "create", rec.NewRecord, rec.NewRecord != nil
	case "MODIFY":
		return "update", rec.NewRecord, rec.NewRecord != nil
	case "REMOVE":
		return "delete", rec.OldRecord, rec.OldRecord != nil
	default:
		return "", nil, false
	}
}
