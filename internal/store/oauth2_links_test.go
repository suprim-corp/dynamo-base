package store_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

func TestOAuth2LinkLifecycleAndCleanup(t *testing.T) {
	d := newAuthTokenStore(t)
	ctx := context.Background()
	const cid = "col000000000010"
	const provider = "mock"
	subject := "subject#with/special+chars"

	if err := d.PutOAuth2LinkIfAbsent(ctx, cid, provider, subject, "rec000000000010"); err != nil {
		t.Fatalf("PutOAuth2LinkIfAbsent: %v", err)
	}
	link, err := d.GetOAuth2Link(ctx, cid, provider, subject)
	if err != nil {
		t.Fatalf("GetOAuth2Link: %v", err)
	}
	if fmt.Sprint(link["recordId"]) != "rec000000000010" || fmt.Sprint(link["providerUserId"]) != subject {
		t.Fatalf("link = %v", link)
	}
	if err := d.PutOAuth2LinkIfAbsent(ctx, cid, provider, subject, "rec000000000011"); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate Put = %v, want ErrConflict", err)
	}
	if err := d.PutOAuth2LinkIfAbsent(ctx, cid, provider, "another-subject", "rec000000000010"); err != nil {
		t.Fatalf("second subject same record: %v", err)
	}
	if err := d.PutOAuth2LinkIfAbsent(ctx, cid, provider, "other-record-subject", "rec000000000011"); err != nil {
		t.Fatalf("other record link: %v", err)
	}

	if err := d.DeleteOAuth2LinksForRecord(ctx, cid, "rec000000000010"); err != nil {
		t.Fatalf("DeleteOAuth2LinksForRecord: %v", err)
	}
	if _, err := d.GetOAuth2Link(ctx, cid, provider, subject); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted record link err = %v, want ErrNotFound", err)
	}
	if _, err := d.GetOAuth2Link(ctx, cid, provider, "another-subject"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second deleted record link err = %v, want ErrNotFound", err)
	}
	if _, err := d.GetOAuth2Link(ctx, cid, provider, "other-record-subject"); err != nil {
		t.Fatalf("unrelated record link was removed: %v", err)
	}

	if err := d.DeleteOAuth2LinksForCollection(ctx, cid); err != nil {
		t.Fatalf("DeleteOAuth2LinksForCollection: %v", err)
	}
	if _, err := d.GetOAuth2Link(ctx, cid, provider, "other-record-subject"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("collection link err = %v, want ErrNotFound", err)
	}
	if err := d.PutOAuth2LinkIfAbsent(ctx, cid, provider, subject, "rec000000000012"); err != nil {
		t.Fatalf("link after cleanup: %v", err)
	}
	if err := d.DeleteOAuth2Link(ctx, cid, provider, subject); err != nil {
		t.Fatalf("DeleteOAuth2Link: %v", err)
	}
	if _, err := d.GetOAuth2Link(ctx, cid, provider, subject); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted link err = %v, want ErrNotFound", err)
	}
	if err := d.DeleteOAuth2Link(ctx, "missing-col", provider, subject); err != nil {
		t.Fatalf("DeleteOAuth2Link missing: %v", err)
	}
}

func TestOAuth2LinkPutIsConcurrencySafe(t *testing.T) {
	d := newAuthTokenStore(t)
	ctx := context.Background()
	const cid = "col000000000020"
	const provider = "mock"
	const subject = "race-subject"

	start := make(chan struct{})
	results := make(chan error, 8)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			results <- d.PutOAuth2LinkIfAbsent(ctx, cid, provider, subject, fmt.Sprintf("rec%015d", i))
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	successes := 0
	conflicts := 0
	for err := range results {
		if err == nil {
			successes++
		} else if errors.Is(err, store.ErrConflict) {
			conflicts++
		} else {
			t.Fatalf("unexpected Put error: %v", err)
		}
	}
	if successes != 1 || conflicts != 7 {
		t.Fatalf("successes=%d conflicts=%d, want 1/7", successes, conflicts)
	}
	link, err := d.GetOAuth2Link(ctx, cid, provider, subject)
	if err != nil {
		t.Fatalf("GetOAuth2Link: %v", err)
	}
	if fmt.Sprint(link["recordId"]) == "" {
		t.Fatalf("winner link missing recordId: %v", link)
	}
}
