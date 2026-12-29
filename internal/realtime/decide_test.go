package realtime

import (
	"context"
	"testing"
	"time"

	"github.com/aws/smithy-go"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

func TestDecideShardStart(t *testing.T) {
	openRoot := store.StreamShard{ID: "root-open"}
	closedRoot := store.StreamShard{ID: "root-closed", EndingSequenceNumber: "100"}
	openChild := store.StreamShard{
		ID:                     "child-open",
		ParentID:               "root-closed",
		StartingSequenceNumber: "50",
	}
	closedChild := store.StreamShard{
		ID:                     "child-closed",
		ParentID:               "root-closed",
		StartingSequenceNumber: "50",
		EndingSequenceNumber:   "60",
	}

	tests := []struct {
		name           string
		shard          store.StreamShard
		checkpoint     string
		parentFollowed bool
		fresh          bool
		wantStart      store.StreamStart
		wantSeq        string
		wantSkip       bool
	}{
		{
			name:      "fresh open root without checkpoint starts latest",
			shard:     openRoot,
			fresh:     true,
			wantStart: store.StreamStartLatest,
		},
		{
			name:      "resumed open root without checkpoint starts trim horizon",
			shard:     openRoot,
			wantStart: store.StreamStartTrimHorizon,
		},
		{
			name:       "any shard with checkpoint resumes after sequence",
			shard:      closedRoot,
			checkpoint: "99",
			fresh:      true,
			wantStart:  store.StreamStartAfterSequence,
			wantSeq:    "99",
		},
		{
			name:     "fresh closed historical root without checkpoint is skipped",
			shard:    closedRoot,
			fresh:    true,
			wantSkip: true,
		},
		{
			name:     "fresh closed historical child of unfollowed parent is skipped",
			shard:    closedChild,
			fresh:    true,
			wantSkip: true,
		},
		{
			name:      "resumed closed root without checkpoint reads from trim horizon",
			shard:     closedRoot,
			wantStart: store.StreamStartTrimHorizon,
		},
		{
			name:      "fresh open child of unfollowed parent starts latest",
			shard:     openChild,
			fresh:     true,
			wantStart: store.StreamStartLatest,
		},
		{
			name:      "resumed open child of unfollowed parent starts trim horizon",
			shard:     openChild,
			wantStart: store.StreamStartTrimHorizon,
		},
		{
			name:           "child of followed parent starts at its starting sequence",
			shard:          openChild,
			parentFollowed: true,
			wantStart:      store.StreamStartAtSequence,
			wantSeq:        "50",
		},
		{
			name:           "child of followed parent without starting sequence uses trim horizon",
			shard:          store.StreamShard{ID: "child-no-seq", ParentID: "root-closed"},
			parentFollowed: true,
			wantStart:      store.StreamStartTrimHorizon,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start, seq, skip := decideShardStart(tt.shard, tt.checkpoint, tt.parentFollowed, tt.fresh)
			if skip != tt.wantSkip {
				t.Fatalf("skip = %v, want %v", skip, tt.wantSkip)
			}
			if skip {
				return
			}
			if start != tt.wantStart || seq != tt.wantSeq {
				t.Fatalf("start = %q seq=%q, want %q seq=%q", start, seq, tt.wantStart, tt.wantSeq)
			}
		})
	}
}

func TestOpenShardIteratorFallsBackToTrimHorizonWhenSequenceTrimmed(t *testing.T) {
	trimmedErr := &smithy.GenericAPIError{Code: "TrimmedDataAccessException"}
	tests := []struct {
		name             string
		shard            store.StreamShard
		checkpoint       string
		parentFollowed   bool
		wantFirstSeq     string
		wantFirstStart   store.StreamStart
		wantFallbackSeq  string
		wantFallbackType store.StreamStart
		wantCheckpoint   string
	}{
		{
			name:             "trimmed checkpoint falls back to trim horizon",
			shard:            store.StreamShard{ID: "shard-1"},
			checkpoint:       "old-checkpoint",
			wantFirstSeq:     "old-checkpoint",
			wantFirstStart:   store.StreamStartAfterSequence,
			wantFallbackSeq:  "",
			wantFallbackType: store.StreamStartTrimHorizon,
			wantCheckpoint:   "",
		},
		{
			name:             "stale child starting sequence falls back to trim horizon",
			shard:            store.StreamShard{ID: "child-1", ParentID: "parent-1", StartingSequenceNumber: "stale-start"},
			parentFollowed:   true,
			wantFirstSeq:     "stale-start",
			wantFirstStart:   store.StreamStartAtSequence,
			wantFallbackSeq:  "",
			wantFallbackType: store.StreamStartTrimHorizon,
			wantCheckpoint:   "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls []struct {
				seq   string
				start store.StreamStart
			}
			get := func(_ context.Context, shardID, sequence string, start store.StreamStart) (string, error) {
				if shardID != tt.shard.ID {
					t.Fatalf("shardID = %q, want %q", shardID, tt.shard.ID)
				}
				calls = append(calls, struct {
					seq   string
					start store.StreamStart
				}{sequence, start})
				if start != store.StreamStartTrimHorizon {
					return "", trimmedErr
				}
				return "trim-horizon-iterator", nil
			}
			iterator, checkpoint, minCreatedAt, skip, err := openShardIterator(
				context.Background(), tt.shard, tt.checkpoint, tt.parentFollowed, true, time.Time{}, get,
			)
			if err != nil {
				t.Fatalf("openShardIterator error: %v", err)
			}
			if skip {
				t.Fatal("openShardIterator skipped shard, want fallback")
			}
			if iterator != "trim-horizon-iterator" {
				t.Fatalf("iterator = %q", iterator)
			}
			if checkpoint != tt.wantCheckpoint {
				t.Fatalf("checkpoint = %q, want %q", checkpoint, tt.wantCheckpoint)
			}
			if !minCreatedAt.IsZero() {
				t.Fatalf("minCreatedAt = %v, want zero for fresh open", minCreatedAt)
			}
			if len(calls) != 2 {
				t.Fatalf("calls = %+v, want first attempt + fallback", calls)
			}
			if calls[0].start != tt.wantFirstStart || calls[0].seq != tt.wantFirstSeq {
				t.Fatalf("first call = %+v, want %q %q", calls[0], tt.wantFirstStart, tt.wantFirstSeq)
			}
			if calls[1].start != tt.wantFallbackType || calls[1].seq != tt.wantFallbackSeq {
				t.Fatalf("fallback call = %+v, want %q %q", calls[1], tt.wantFallbackType, tt.wantFallbackSeq)
			}
		})
	}
}

func TestOpenShardIteratorDoesNotLoopOnTrimmedTrimHorizon(t *testing.T) {
	get := func(context.Context, string, string, store.StreamStart) (string, error) {
		return "", &smithy.GenericAPIError{Code: "TrimmedDataAccessException"}
	}
	_, _, _, _, err := openShardIterator(context.Background(), store.StreamShard{ID: "shard-1"}, "", false, true, time.Time{}, get)
	if err == nil {
		t.Fatal("expected error when TRIM_HORIZON itself is trimmed")
	}
}

func TestOpenShardIteratorResumeAppliesScopeCutoff(t *testing.T) {
	scopeStart := time.Unix(1700000000, 0)
	var gotStart store.StreamStart
	get := func(_ context.Context, _ string, _ string, start store.StreamStart) (string, error) {
		gotStart = start
		return "iterator", nil
	}
	iterator, checkpoint, minCreatedAt, skip, err := openShardIterator(
		context.Background(),
		store.StreamShard{ID: "root-open"},
		"", false, false, scopeStart, get,
	)
	if err != nil || skip || iterator != "iterator" || checkpoint != "" {
		t.Fatalf("openShardIterator = %q %q %v %v", iterator, checkpoint, skip, err)
	}
	if gotStart != store.StreamStartTrimHorizon {
		t.Fatalf("start = %q, want TRIM_HORIZON", gotStart)
	}
	if !minCreatedAt.Equal(scopeStart) {
		t.Fatalf("minCreatedAt = %v, want %v", minCreatedAt, scopeStart)
	}
}

func TestOpenShardIteratorTrimmedFallbackAppliesCutoff(t *testing.T) {
	trimmedErr := &smithy.GenericAPIError{Code: "TrimmedDataAccessException"}
	cutoff := time.Unix(1700000000, 0)
	get := func(_ context.Context, _ string, seq string, start store.StreamStart) (string, error) {
		if start == store.StreamStartTrimHorizon {
			return "trimmed-iterator", nil
		}
		return "", trimmedErr
	}
	iterator, checkpoint, minCreatedAt, skip, err := openShardIterator(
		context.Background(),
		store.StreamShard{ID: "shard-1"},
		"old-checkpoint", false, false, cutoff, get,
	)
	if err != nil || skip || iterator != "trimmed-iterator" || checkpoint != "" {
		t.Fatalf("openShardIterator = %q %q %v %v", iterator, checkpoint, skip, err)
	}
	if !minCreatedAt.Equal(cutoff) {
		t.Fatalf("minCreatedAt = %v, want %v", minCreatedAt, cutoff)
	}
}

func TestCutoffForUsesLatestCheckpointTime(t *testing.T) {
	scopeStart := time.Unix(1700000000, 0)
	olderCheckpoint := scopeStart.Add(-5 * time.Minute)
	newerCheckpoint := scopeStart.Add(5 * time.Minute)
	c := &Consumer{scopeStart: scopeStart, resumeSkew: time.Minute}
	if got, want := c.cutoffFor(time.Time{}), scopeStart.Add(-time.Minute); !got.Equal(want) {
		t.Fatalf("scope cutoff = %v, want %v", got, want)
	}
	if got, want := c.cutoffFor(newerCheckpoint), newerCheckpoint.Add(-time.Minute); !got.Equal(want) {
		t.Fatalf("checkpoint cutoff = %v, want %v", got, want)
	}
	if got, want := c.cutoffFor(olderCheckpoint), scopeStart.Add(-time.Minute); !got.Equal(want) {
		t.Fatalf("older checkpoint cutoff = %v, want scope cutoff %v", got, want)
	}
}

func TestStreamResetErrorClassification(t *testing.T) {
	expired := &smithy.GenericAPIError{Code: "ExpiredIteratorException"}
	trimmed := &smithy.GenericAPIError{Code: "TrimmedDataAccessException"}
	other := &smithy.GenericAPIError{Code: "ProvisionedThroughputExceededException"}

	if !isExpiredIteratorError(expired) || isTrimmedAccessError(expired) {
		t.Fatal("ExpiredIteratorException classified incorrectly")
	}
	if !isTrimmedAccessError(trimmed) || isExpiredIteratorError(trimmed) {
		t.Fatal("TrimmedDataAccessException classified incorrectly")
	}
	if isExpiredIteratorError(other) || isTrimmedAccessError(other) {
		t.Fatal("unrelated error classified as reset")
	}
}

func TestSortShardsParentFirst(t *testing.T) {
	shards := []store.StreamShard{
		{ID: "grandchild", ParentID: "child"},
		{ID: "child", ParentID: "root"},
		{ID: "root"},
	}
	sortShardsParentFirst(shards)
	got := []string{shards[0].ID, shards[1].ID, shards[2].ID}
	want := []string{"root", "child", "grandchild"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order = %v, want %v", got, want)
		}
	}
}
