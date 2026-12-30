// Package realtime consumes DynamoDB Streams and forwards record changes.
package realtime

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"sort"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

const (
	defaultPollInterval     = 500 * time.Millisecond
	defaultDiscoverInterval = 5 * time.Second
	initialShardTimeout     = 15 * time.Second
	maxSeenEvents           = 2048
	defaultMetricsInterval  = 60 * time.Second
	defaultResumeClockSkew  = 2 * time.Minute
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

// WithResumeClockSkew sets how far before the stored scope start / checkpoint
// save time a resumed consumer begins filtering unseen-shard records. The
// local clock is compared with DynamoDB event timestamps, so allow for clock
// skew and NTP drift; negative values are rejected.
func WithResumeClockSkew(d time.Duration) Option {
	return func(c *Consumer) {
		c.resumeSkew = d
	}
}

// WithMetricsNamespace enables CloudWatch EMF metrics under namespace.
func WithMetricsNamespace(namespace string) Option {
	return func(c *Consumer) {
		c.metricsNamespace = namespace
	}
}

// WithMetricsInterval sets how often aggregated EMF metrics are emitted.
func WithMetricsInterval(d time.Duration) Option {
	return func(c *Consumer) {
		if d > 0 {
			c.metricsEvery = d
		}
	}
}

// WithMetricsWriter overrides the writer used for EMF JSON log lines.
func WithMetricsWriter(w io.Writer) Option {
	return func(c *Consumer) {
		if w != nil {
			c.metricsWriter = w
		}
	}
}

type shardCursor struct {
	iterator     string
	checkpoint   string
	checkpointAt time.Time
	minCreatedAt time.Time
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
	scopeStart    time.Time
	scopeFresh    bool
	resumeSkew    time.Duration
	putCheckpoint func(ctx context.Context, scope, shardID, sequence string) error

	metricsNamespace string
	metricsWriter    io.Writer
	metricsEvery     time.Duration
	lastMetrics      time.Time
	metricRecords    int
	metricErrors     int
	metricMaxLag     float64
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
		metricsWriter: os.Stdout,
		metricsEvery:  defaultMetricsInterval,
		lastMetrics:   time.Now(),
		resumeSkew:    defaultResumeClockSkew,
		putCheckpoint: d.PutStreamCheckpoint,
	}
	for _, opt := range opts {
		opt(c)
	}
	if len(c.instanceID) > 200 {
		return nil, errors.New("realtime instance id is too long")
	}
	if c.resumeSkew < 0 {
		return nil, errors.New("realtime resume clock skew must not be negative")
	}
	if _, err := d.StreamARN(ctx); err != nil {
		return nil, err
	}
	startedAt, fresh, err := d.EnsureStreamScopeStart(ctx, c.instanceID, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	c.scopeFresh = fresh
	c.scopeStart = startedAt
	if err := c.discover(ctx, true); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Consumer) scopeCutoff() time.Time {
	if c.scopeStart.IsZero() {
		return time.Time{}
	}
	return c.scopeStart.Add(-c.resumeSkew)
}

func (c *Consumer) cutoffFor(checkpointUpdated time.Time) time.Time {
	cutoff := c.scopeCutoff()
	if !checkpointUpdated.IsZero() {
		candidate := checkpointUpdated.Add(-c.resumeSkew)
		if candidate.After(cutoff) {
			cutoff = candidate
		}
	}
	return cutoff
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
					c.metricErrors++
					log.Printf("[realtime] shard discovery error: %v", err)
				}
			}
			c.maybeEmitMetrics()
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
			c.metricErrors++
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
		if !st.minCreatedAt.IsZero() && !rec.CreatedAt.IsZero() && rec.CreatedAt.Before(st.minCreatedAt) {
			lastSeq = rec.SequenceNumber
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
		c.metricRecords++
		if !rec.CreatedAt.IsZero() {
			if lag := time.Since(rec.CreatedAt).Seconds(); lag > c.metricMaxLag {
				c.metricMaxLag = lag
			}
		}
		c.markSeen(rec.EventID)
		lastSeq = rec.SequenceNumber
	}
	if lastSeq != "" && lastSeq != st.checkpoint {
		if err := c.putCheckpoint(ctx, c.instanceID, id, lastSeq); err != nil {
			if ctx.Err() == nil {
				log.Printf("[realtime] save checkpoint shard=%s: %v", id, err)
			}
		} else {
			st.checkpoint = lastSeq
			st.checkpointAt = time.Now().UTC()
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

func (c *Consumer) maybeEmitMetrics() {
	if c.metricsNamespace == "" || c.metricsWriter == nil || c.metricsEvery <= 0 {
		return
	}
	if time.Since(c.lastMetrics) < c.metricsEvery {
		return
	}
	now := time.Now()
	data, err := encodeEMFMetrics(
		c.metricsNamespace,
		c.d.TableName(),
		c.metricRecords,
		c.metricErrors,
		len(c.shards),
		c.metricMaxLag,
		now,
	)
	if err != nil {
		log.Printf("[realtime] metrics encode error: %v", err)
		return
	}
	if _, err := c.metricsWriter.Write(append(data, '\n')); err != nil {
		log.Printf("[realtime] metrics write error: %v", err)
		return
	}
	c.lastMetrics = now
	c.metricRecords = 0
	c.metricErrors = 0
	c.metricMaxLag = 0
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
