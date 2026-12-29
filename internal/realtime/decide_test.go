package realtime

import (
	"testing"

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
		wantStart      store.StreamStart
		wantSeq        string
		wantSkip       bool
	}{
		{
			name:      "open root without checkpoint starts latest",
			shard:     openRoot,
			wantStart: store.StreamStartLatest,
		},
		{
			name:       "any shard with checkpoint resumes after sequence",
			shard:      closedRoot,
			checkpoint: "99",
			wantStart:  store.StreamStartAfterSequence,
			wantSeq:    "99",
		},
		{
			name:     "closed historical root without checkpoint is skipped",
			shard:    closedRoot,
			wantSkip: true,
		},
		{
			name:     "closed historical child of unfollowed parent is skipped",
			shard:    closedChild,
			wantSkip: true,
		},
		{
			name:      "open child of unfollowed parent starts latest",
			shard:     openChild,
			wantStart: store.StreamStartLatest,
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
			start, seq, skip := decideShardStart(tt.shard, tt.checkpoint, tt.parentFollowed)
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
