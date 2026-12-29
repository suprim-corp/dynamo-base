package api_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

type sseEvent struct {
	ID    string
	Event string
	Data  string
}

type sseConn struct {
	events chan sseEvent
	cancel context.CancelFunc
}

func openRealtime(t *testing.T, baseURL string) *sseConn {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/realtime", nil)
	if err != nil {
		cancel()
		t.Fatalf("new realtime request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatalf("open realtime: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		cancel()
		t.Fatalf("realtime status = %d, want 200", resp.StatusCode)
	}
	conn := &sseConn{events: make(chan sseEvent, 32), cancel: cancel}
	go func() {
		defer close(conn.events)
		defer resp.Body.Close()
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)
		var current sseEvent
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				if current.Event != "" {
					select {
					case conn.events <- current:
					case <-ctx.Done():
						return
					}
				}
				current = sseEvent{}
				continue
			}
			switch {
			case strings.HasPrefix(line, "id:"):
				current.ID = strings.TrimPrefix(line, "id:")
			case strings.HasPrefix(line, "event:"):
				current.Event = strings.TrimPrefix(line, "event:")
			case strings.HasPrefix(line, "data:"):
				current.Data += strings.TrimPrefix(line, "data:")
			}
		}
	}()
	t.Cleanup(func() {
		cancel()
		_ = resp.Body.Close()
	})
	return conn
}

func (c *sseConn) next(t *testing.T, timeout time.Duration) sseEvent {
	t.Helper()
	select {
	case ev, ok := <-c.events:
		if !ok {
			t.Fatal("realtime stream closed")
		}
		return ev
	case <-time.After(timeout):
		t.Fatal("timed out waiting for realtime event")
	}
	return sseEvent{}
}

func connectRealtime(t *testing.T, baseURL string) (string, *sseConn) {
	t.Helper()
	conn := openRealtime(t, baseURL)
	ev := conn.next(t, 5*time.Second)
	if ev.Event != "PB_CONNECT" {
		t.Fatalf("first event = %q, want PB_CONNECT", ev.Event)
	}
	if ev.ID == "" {
		t.Fatal("PB_CONNECT event has empty id")
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(ev.Data), &payload); err != nil {
		t.Fatalf("PB_CONNECT data %q: %v", ev.Data, err)
	}
	if payload["clientId"] != ev.ID {
		t.Fatalf("PB_CONNECT clientId = %v, id = %q", payload["clientId"], ev.ID)
	}
	return ev.ID, conn
}

func (e *testEnv) subscribeRealtime(clientID, token string, subs []string) (int, map[string]any) {
	e.t.Helper()
	items := make([]any, 0, len(subs))
	for _, sub := range subs {
		items = append(items, sub)
	}
	return e.do("POST", "/api/realtime", token, map[string]any{
		"clientId":      clientID,
		"subscriptions": items,
	})
}

func decodeRealtimeRecord(t *testing.T, ev sseEvent) (string, map[string]any) {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal([]byte(ev.Data), &payload); err != nil {
		t.Fatalf("event data %q: %v", ev.Data, err)
	}
	action, _ := payload["action"].(string)
	record, _ := payload["record"].(map[string]any)
	if action == "" || record == nil {
		t.Fatalf("event payload missing action/record: %v", payload)
	}
	return action, record
}
