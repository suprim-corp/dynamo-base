package core

import "testing"

func TestRealtimeAuthClientSync(t *testing.T) {
	col := map[string]any{
		"id":   "colauth00000001",
		"name": "rt_users",
		"type": CollectionTypeAuth,
	}
	rec := map[string]any{"id": "recauth00000001", "tokenKey": "old-key"}
	actor := &Actor{Record: rec, Collection: col}

	b := newRealtimeBroker()
	client := b.Register("127.0.0.1")
	client.actor = actor
	other := b.Register("127.0.0.2")
	other.actor = &Actor{
		Record:     map[string]any{"id": "recauth00000002", "tokenKey": "other-key"},
		Collection: col,
	}

	// A normal profile update refreshes the cached actor record.
	updated := map[string]any{"id": "recauth00000001", "tokenKey": "old-key", "name": "Renamed"}
	b.mu.Lock()
	b.syncAuthClientLocked(col, "update", updated)
	b.mu.Unlock()
	if client.actor == nil || client.actor.Record["name"] != "Renamed" {
		t.Fatalf("actor not refreshed on profile update: %+v", client.actor)
	}

	// A rotated tokenKey revokes the connection's auth state.
	rotated := map[string]any{"id": "recauth00000001", "tokenKey": "new-key"}
	b.mu.Lock()
	b.syncAuthClientLocked(col, "update", rotated)
	b.mu.Unlock()
	if client.actor != nil {
		t.Fatalf("actor was not cleared after tokenKey rotation: %+v", client.actor)
	}
	if other.actor == nil {
		t.Fatal("unrelated auth client was cleared")
	}

	// Deleting an auth record clears that user's auth state.
	client.actor = actor
	b.mu.Lock()
	b.syncAuthClientLocked(col, "delete", rec)
	b.mu.Unlock()
	if client.actor != nil {
		t.Fatal("actor was not cleared after auth record delete")
	}

	// Changing the collection auth secret clears every actor from that collection.
	client.actor = actor
	b.resetAuthForCollection(collectionID(col))
	if client.actor != nil || other.actor != nil {
		t.Fatal("collection auth reset did not clear all collection actors")
	}
}
