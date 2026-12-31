package store_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/suprim-corp/dynamo-base/internal/store"
	"github.com/suprim-corp/dynamo-base/internal/testdynamo"
)

func newAuthTokenStore(t *testing.T) *store.Dynamo {
	t.Helper()
	testdynamo.Require(t)
	return testdynamo.New(t, "dynamo_base_auth_tokens")
}

func TestAuthTokenLifecycleAndSingleUse(t *testing.T) {
	d := newAuthTokenStore(t)
	ctx := context.Background()
	const cid = "col000000000001"
	const rid = "rec000000000001"
	const typ = "verification"
	item := map[string]any{"tokenHash": "hash-one", "email": "a@example.com", "expiresAt": int64(100)}

	if err := d.PutAuthToken(ctx, cid, rid, typ, item); err != nil {
		t.Fatalf("PutAuthToken: %v", err)
	}
	got, err := d.GetAuthToken(ctx, cid, rid, typ)
	if err != nil {
		t.Fatalf("GetAuthToken: %v", err)
	}
	if fmt.Sprint(got["tokenHash"]) != "hash-one" {
		t.Fatalf("token = %v", got)
	}
	if _, err := d.ConsumeAuthToken(ctx, cid, rid, typ, "wrong"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("wrong hash consume err = %v, want ErrNotFound", err)
	}
	if _, err := d.GetAuthToken(ctx, cid, rid, typ); err != nil {
		t.Fatalf("wrong hash must not delete token: %v", err)
	}
	old, err := d.ConsumeAuthToken(ctx, cid, rid, typ, "hash-one")
	if err != nil {
		t.Fatalf("ConsumeAuthToken: %v", err)
	}
	if fmt.Sprint(old["email"]) != "a@example.com" {
		t.Fatalf("old token = %v", old)
	}
	if _, err := d.ConsumeAuthToken(ctx, cid, rid, typ, "hash-one"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("reused consume err = %v, want ErrNotFound", err)
	}
	if _, err := d.GetAuthToken(ctx, cid, rid, typ); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("Get after consume err = %v, want ErrNotFound", err)
	}
	if err := d.DeleteAuthToken(ctx, cid, rid, typ); err != nil {
		t.Fatalf("DeleteAuthToken missing: %v", err)
	}
}

func TestAuthTokenConsumeIsAtomic(t *testing.T) {
	d := newAuthTokenStore(t)
	ctx := context.Background()
	const cid = "col000000000002"
	const rid = "rec000000000002"
	const typ = "password_reset"
	if err := d.PutAuthToken(ctx, cid, rid, typ, map[string]any{"tokenHash": "hash-race"}); err != nil {
		t.Fatalf("PutAuthToken: %v", err)
	}
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := d.ConsumeAuthToken(ctx, cid, rid, typ, "hash-race")
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	success, notFound := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			success++
		case errors.Is(err, store.ErrNotFound):
			notFound++
		default:
			t.Fatalf("unexpected consume error: %v", err)
		}
	}
	if success != 1 || notFound != 1 {
		t.Fatalf("consume results success=%d notFound=%d", success, notFound)
	}
}

func TestPutAuthTokenIfAbsentPreservesExistingToken(t *testing.T) {
	d := newAuthTokenStore(t)
	ctx := context.Background()
	const cid = "col000000000004"
	const rid = "rec000000000004"
	const typ = "verification"
	if err := d.PutAuthToken(ctx, cid, rid, typ, map[string]any{"tokenHash": "first"}); err != nil {
		t.Fatalf("PutAuthToken: %v", err)
	}
	err := d.PutAuthTokenIfAbsent(ctx, cid, rid, typ, map[string]any{"tokenHash": "second"})
	if !errors.Is(err, store.ErrConflict) {
		t.Fatalf("PutAuthTokenIfAbsent over existing = %v, want ErrConflict", err)
	}
	got, err := d.GetAuthToken(ctx, cid, rid, typ)
	if err != nil || fmt.Sprint(got["tokenHash"]) != "first" {
		t.Fatalf("existing token changed: %v err=%v", got, err)
	}
	if err := d.DeleteAuthToken(ctx, cid, rid, typ); err != nil {
		t.Fatalf("DeleteAuthToken: %v", err)
	}
	if err := d.PutAuthTokenIfAbsent(ctx, cid, rid, typ, map[string]any{"tokenHash": "second"}); err != nil {
		t.Fatalf("PutAuthTokenIfAbsent after delete: %v", err)
	}
}

func TestPutAuthTokenIfEtagRequiresMatchingVersion(t *testing.T) {
	d := newAuthTokenStore(t)
	ctx := context.Background()
	const cid = "col000000000005"
	const rid = "rec000000000005"
	const typ = "otp"
	if err := d.PutAuthToken(ctx, cid, rid, typ, map[string]any{"etag": "v1", "attempts": int64(0)}); err != nil {
		t.Fatalf("PutAuthToken: %v", err)
	}
	err := d.PutAuthTokenIfEtag(ctx, cid, rid, typ, "wrong", map[string]any{"etag": "v2", "attempts": int64(1)})
	if !errors.Is(err, store.ErrConflict) {
		t.Fatalf("wrong etag err = %v, want ErrConflict", err)
	}
	if err := d.PutAuthTokenIfEtag(ctx, cid, rid, typ, "v1", map[string]any{"etag": "v2", "attempts": int64(1)}); err != nil {
		t.Fatalf("matching etag update: %v", err)
	}
	got, err := d.GetAuthToken(ctx, cid, rid, typ)
	if err != nil || fmt.Sprint(got["etag"]) != "v2" || fmt.Sprint(got["attempts"]) != "1" {
		t.Fatalf("updated token = %v err=%v", got, err)
	}
}

func TestDeleteRecordsRemovesAuthTokens(t *testing.T) {
	d := newAuthTokenStore(t)
	ctx := context.Background()
	const cid = "col000000000003"
	if err := d.PutAuthToken(ctx, cid, "rec000000000003", "verification", map[string]any{"tokenHash": "h"}); err != nil {
		t.Fatalf("PutAuthToken: %v", err)
	}
	if err := d.DeleteRecords(ctx, cid); err != nil {
		t.Fatalf("DeleteRecords: %v", err)
	}
	if _, err := d.GetAuthToken(ctx, cid, "rec000000000003", "verification"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("token remained after DeleteRecords: %v", err)
	}
}
