package core

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

func newCoreTestApp(t *testing.T) (*App, *store.Dynamo) {
	t.Helper()
	endpoint := os.Getenv("DYNAMO_BASE_ENDPOINT")
	if endpoint == "" {
		t.Skip("DYNAMO_BASE_ENDPOINT not set; skipping core integration test")
	}
	st, err := store.NewDynamo(context.Background(), store.DynamoConfig{
		Table:    fmt.Sprintf("dynamo_base_core_%d", time.Now().UnixNano()),
		Region:   "us-east-1",
		Endpoint: endpoint,
	})
	if err != nil {
		t.Fatalf("NewDynamo: %v", err)
	}
	return New(st), st
}

func superuserRecord(t *testing.T, st *store.Dynamo, col map[string]any, email string) map[string]any {
	t.Helper()
	records, err := st.ListRecords(context.Background(), collectionID(col))
	if err != nil {
		t.Fatalf("ListRecords: %v", err)
	}
	for _, rec := range records {
		if strVal(rec, "email") == email {
			return rec
		}
	}
	t.Fatalf("record %s not found", email)
	return nil
}

func TestAuthWritesRevokeRealtimeActorImmediately(t *testing.T) {
	app, st := newCoreTestApp(t)
	ctx := context.Background()
	col, err := app.EnsureSuperusersCollection(ctx)
	if err != nil {
		t.Fatalf("EnsureSuperusersCollection: %v", err)
	}
	if _, err := app.UpsertSuperuser(ctx, "rotate@example.com", "oldpass123"); err != nil {
		t.Fatalf("UpsertSuperuser rotate: %v", err)
	}
	rec := superuserRecord(t, st, col, "rotate@example.com")
	actor := &Actor{Record: rec, Collection: col, IsSuperuser: true}
	client := app.Realtime().Register("127.0.0.1")
	if err := app.Realtime().Subscribe(client.ID(), "127.0.0.1", actor, []string{"_superusers/*"}); err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	if _, err := app.UpdateRecord(ctx, col, strVal(rec, "id"), map[string]any{
		"password":        "newpass456",
		"passwordConfirm": "newpass456",
	}, actor, nil); err != nil {
		t.Fatalf("UpdateRecord password: %v", err)
	}
	if err := app.Realtime().Subscribe(client.ID(), "127.0.0.1", nil, []string{"_superusers/*"}); err != nil {
		t.Fatalf("actor remained authenticated after password rotation: %v", err)
	}

	if _, err := app.UpsertSuperuser(ctx, "delete@example.com", "oldpass123"); err != nil {
		t.Fatalf("UpsertSuperuser delete: %v", err)
	}
	rec2 := superuserRecord(t, st, col, "delete@example.com")
	actor2 := &Actor{Record: rec2, Collection: col, IsSuperuser: true}
	client2 := app.Realtime().Register("127.0.0.2")
	if err := app.Realtime().Subscribe(client2.ID(), "127.0.0.2", actor2, []string{"_superusers/*"}); err != nil {
		t.Fatalf("Subscribe delete client: %v", err)
	}
	if err := app.DeleteRecord(ctx, col, strVal(rec2, "id"), actor); err != nil {
		t.Fatalf("DeleteRecord: %v", err)
	}
	if err := app.Realtime().Subscribe(client2.ID(), "127.0.0.2", nil, []string{"_superusers/*"}); err != nil {
		t.Fatalf("actor remained authenticated after auth record deletion: %v", err)
	}
}
