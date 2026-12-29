package api_test

import (
	"net/http"
	"testing"
	"time"
)

func TestRealtimeRecordEventsLifecycle(t *testing.T) {
	e := newEnv(t)
	suToken := e.loginSuperuser()

	status, col := e.do("POST", "/api/collections", suToken, map[string]any{
		"name": "rt_events", "type": "base",
		"fields": []any{
			map[string]any{"name": "title", "type": "text"},
			map[string]any{"name": "secret", "type": "text", "hidden": true},
		},
		"listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
	})
	if status != http.StatusOK {
		t.Fatalf("create rt_events = %d %v", status, col)
	}
	status, other := e.do("POST", "/api/collections", suToken, map[string]any{
		"name": "rt_other", "type": "base",
		"fields":   []any{map[string]any{"name": "title", "type": "text"}},
		"listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
	})
	if status != http.StatusOK {
		t.Fatalf("create rt_other = %d %v", status, other)
	}

	clientID, conn := connectRealtime(t, e.base)
	if status, out := e.subscribeRealtime(clientID, "", []string{"rt_events/*"}); status != http.StatusNoContent {
		t.Fatalf("subscribe wildcard = %d %v, want 204", status, out)
	}

	status, created := e.do("POST", "/api/collections/rt_events/records", "", map[string]any{
		"title": "hello", "secret": "hidden-value",
	})
	if status != http.StatusOK {
		t.Fatalf("create record = %d %v", status, created)
	}
	recID, _ := created["id"].(string)
	ev := conn.next(t, 5*time.Second)
	if ev.Event != "rt_events/*" {
		t.Fatalf("create event name = %q, want rt_events/*", ev.Event)
	}
	action, rec := decodeRealtimeRecord(t, ev)
	if action != "create" || rec["id"] != recID || rec["title"] != "hello" {
		t.Fatalf("create event = %s %v", action, rec)
	}
	if _, exists := rec["secret"]; exists {
		t.Fatalf("hidden field leaked in realtime event: %v", rec)
	}

	if status, out := e.subscribeRealtime(clientID, "", []string{"rt_events/" + recID}); status != http.StatusNoContent {
		t.Fatalf("subscribe record = %d %v, want 204", status, out)
	}
	status, updated := e.do("PATCH", "/api/collections/rt_events/records/"+recID, "", map[string]any{"title": "changed"})
	if status != http.StatusOK {
		t.Fatalf("update record = %d %v", status, updated)
	}
	ev = conn.next(t, 5*time.Second)
	if ev.Event != "rt_events/"+recID {
		t.Fatalf("update event name = %q, want rt_events/%s", ev.Event, recID)
	}
	action, rec = decodeRealtimeRecord(t, ev)
	if action != "update" || rec["title"] != "changed" {
		t.Fatalf("update event = %s %v", action, rec)
	}

	status, _ = e.do("DELETE", "/api/collections/rt_events/records/"+recID, "", nil)
	if status != http.StatusNoContent {
		t.Fatalf("delete record = %d, want 204", status)
	}
	ev = conn.next(t, 5*time.Second)
	if ev.Event != "rt_events/"+recID {
		t.Fatalf("delete event name = %q, want rt_events/%s", ev.Event, recID)
	}
	action, rec = decodeRealtimeRecord(t, ev)
	if action != "delete" || rec["id"] != recID || rec["title"] != "changed" {
		t.Fatalf("delete event = %s %v", action, rec)
	}

	if status, out := e.subscribeRealtime(clientID, "", nil); status != http.StatusNoContent {
		t.Fatalf("unsubscribe = %d %v, want 204", status, out)
	}
	status, leaked := e.do("POST", "/api/collections/rt_events/records", "", map[string]any{"title": "no-sub"})
	if status != http.StatusOK {
		t.Fatalf("create after unsubscribe = %d %v", status, leaked)
	}
	if status, out := e.subscribeRealtime(clientID, "", []string{"rt_other/*"}); status != http.StatusNoContent {
		t.Fatalf("subscribe other = %d %v, want 204", status, out)
	}
	status, marker := e.do("POST", "/api/collections/rt_other/records", "", map[string]any{"title": "marker"})
	if status != http.StatusOK {
		t.Fatalf("create marker = %d %v", status, marker)
	}
	ev = conn.next(t, 5*time.Second)
	if ev.Event != "rt_other/*" {
		t.Fatalf("event after unsubscribe = %q (%s), want rt_other/* only", ev.Event, ev.Data)
	}
	_, rec = decodeRealtimeRecord(t, ev)
	if rec["title"] != "marker" {
		t.Fatalf("unexpected leaked event record: %v", rec)
	}
}

func TestRealtimeRulesAndAuthUpgrade(t *testing.T) {
	e := newEnv(t)
	suToken := e.loginSuperuser()

	status, priv := e.do("POST", "/api/collections", suToken, map[string]any{
		"name": "rt_private", "type": "base",
		"fields":   []any{map[string]any{"name": "title", "type": "text"}},
		"listRule": nil, "viewRule": nil, "createRule": nil, "updateRule": nil, "deleteRule": nil,
	})
	if status != http.StatusOK {
		t.Fatalf("create rt_private = %d %v", status, priv)
	}
	status, pub := e.do("POST", "/api/collections", suToken, map[string]any{
		"name": "rt_public", "type": "base",
		"fields":   []any{map[string]any{"name": "title", "type": "text"}},
		"listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
	})
	if status != http.StatusOK {
		t.Fatalf("create rt_public = %d %v", status, pub)
	}

	guestID, guestConn := connectRealtime(t, e.base)
	if status, out := e.subscribeRealtime(guestID, "", []string{"rt_private/*", "rt_public/*"}); status != http.StatusNoContent {
		t.Fatalf("guest subscribe = %d %v, want 204", status, out)
	}
	adminID, adminConn := connectRealtime(t, e.base)
	if status, out := e.subscribeRealtime(adminID, suToken, []string{"rt_private/*"}); status != http.StatusNoContent {
		t.Fatalf("admin subscribe = %d %v, want 204", status, out)
	}

	status, privateRec := e.do("POST", "/api/collections/rt_private/records", suToken, map[string]any{"title": "top secret"})
	if status != http.StatusOK {
		t.Fatalf("create private record = %d %v", status, privateRec)
	}
	ev := adminConn.next(t, 5*time.Second)
	if ev.Event != "rt_private/*" {
		t.Fatalf("admin event name = %q", ev.Event)
	}
	action, rec := decodeRealtimeRecord(t, ev)
	if action != "create" || rec["title"] != "top secret" {
		t.Fatalf("admin event = %s %v", action, rec)
	}

	status, publicRec := e.do("POST", "/api/collections/rt_public/records", "", map[string]any{"title": "public marker"})
	if status != http.StatusOK {
		t.Fatalf("create public record = %d %v", status, publicRec)
	}
	ev = guestConn.next(t, 5*time.Second)
	if ev.Event != "rt_public/*" {
		t.Fatalf("guest event = %q (%s), want rt_public/* (private leaked)", ev.Event, ev.Data)
	}
	_, rec = decodeRealtimeRecord(t, ev)
	if rec["title"] != "public marker" {
		t.Fatalf("guest unexpected event: %v", rec)
	}
}

func TestRealtimeSubscribeValidationAndAuthMismatch(t *testing.T) {
	e := newEnv(t)
	suToken := e.loginSuperuser()
	clientID, _ := connectRealtime(t, e.base)

	status, out := e.do("POST", "/api/realtime", "", map[string]any{
		"clientId":      "missingclientid",
		"subscriptions": []any{"posts/*"},
	})
	if status != http.StatusNotFound {
		t.Fatalf("missing client status = %d %v, want 404", status, out)
	}
	status, out = e.subscribeRealtime(clientID, "", []string{"posts/*\nevent:injected"})
	if status != http.StatusBadRequest {
		t.Fatalf("newline subscription status = %d %v, want 400", status, out)
	}
	status, out = e.subscribeRealtime(clientID, suToken, []string{"posts/*"})
	if status != http.StatusNoContent {
		t.Fatalf("guest to auth subscribe = %d %v, want 204", status, out)
	}
	status, out = e.subscribeRealtime(clientID, "", []string{"posts/*"})
	if status != http.StatusForbidden {
		t.Fatalf("auth downgrade subscribe = %d %v, want 403", status, out)
	}
}
