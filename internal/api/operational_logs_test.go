package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestLogsAPIFilterPaginationRedactionAndInvalidInput(t *testing.T) {
	env := newEnv(t)
	su := env.loginSuperuser()
	ctx := context.Background()
	if err := env.app.RecordLog(ctx, map[string]any{"level": "info", "message": "info probe"}); err != nil {
		t.Fatalf("RecordLog info: %v", err)
	}
	if err := env.app.RecordLog(ctx, map[string]any{"level": "error", "message": "error probe"}); err != nil {
		t.Fatalf("RecordLog error: %v", err)
	}
	status, _ := env.do("GET", "/api/collections?token=query-secret-probe", su, nil)
	if status != http.StatusOK {
		t.Fatalf("collections request status = %d", status)
	}

	status, page := env.do("GET", "/api/logs?level=error&limit=50", su, nil)
	if status != http.StatusOK {
		t.Fatalf("GET logs error = %d %v", status, page)
	}
	foundError := false
	for _, raw := range page["items"].([]any) {
		item := raw.(map[string]any)
		if item["message"] == "error probe" {
			foundError = true
		}
		if item["message"] == "info probe" {
			t.Fatalf("level filter returned info log: %v", page)
		}
	}
	if !foundError {
		t.Fatalf("error probe missing from filtered logs: %v", page)
	}

	var all map[string]any
	deadline := time.Now().Add(3 * time.Second)
	for {
		status, all = env.do("GET", "/api/logs?limit=200", su, nil)
		if status != http.StatusOK {
			t.Fatalf("GET logs all = %d %v", status, all)
		}
		if strings.Contains(toJSONString(all), `"path":"/api/collections"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("request log for /api/collections did not arrive: %v", all)
		}
		time.Sleep(25 * time.Millisecond)
	}
	encoded := toJSONString(all)
	for _, secret := range []string{su, "query-secret-probe"} {
		if strings.Contains(encoded, secret) {
			t.Fatalf("logs leaked %q: %v", secret, all)
		}
	}
	foundRequest := false
	for _, raw := range all["items"].([]any) {
		item := raw.(map[string]any)
		if item["path"] == "/api/collections" && item["method"] == "GET" {
			foundRequest = true
			if item["requestId"] == nil || item["status"] == nil {
				t.Fatalf("request log missing fields: %v", item)
			}
		}
	}
	if !foundRequest {
		t.Fatalf("request log for /api/collections missing: %v", all)
	}

	for i, message := range []string{"page-probe-1", "page-probe-2", "page-probe-3"} {
		if err := env.app.RecordLog(ctx, map[string]any{"level": "info", "message": message}); err != nil {
			t.Fatalf("RecordLog page %d: %v", i, err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	status, first := env.do("GET", "/api/logs?limit=1", su, nil)
	if status != http.StatusOK {
		t.Fatalf("first page = %d %v", status, first)
	}
	firstItems := first["items"].([]any)
	if len(firstItems) != 1 || firstItems[0].(map[string]any)["message"] != "page-probe-3" {
		t.Fatalf("first page items = %v", firstItems)
	}
	cursor, _ := first["nextCursor"].(string)
	if cursor == "" {
		t.Fatalf("missing next cursor: %v", first)
	}
	status, second := env.do("GET", "/api/logs?limit=1&cursor="+cursor, su, nil)
	if status != http.StatusOK {
		t.Fatalf("second page = %d %v", status, second)
	}
	secondItems := second["items"].([]any)
	if len(secondItems) != 1 || secondItems[0].(map[string]any)["message"] != "page-probe-2" {
		t.Fatalf("second page items = %v", secondItems)
	}

	for _, tc := range []struct {
		query string
		field string
	}{
		{"level=verbose", "level"},
		{"from=not-a-time", "from"},
		{"to=not-a-time", "to"},
		{"limit=abc", "limit"},
		{"limit=0", "limit"},
		{"limit=500", "limit"},
		{"from=2026-12-31T00:00:00Z&to=2026-12-30T00:00:00Z", "to"},
		{"from=2025-01-01T00:00:00Z&to=2026-12-31T00:00:00Z", "from"},
		{"cursor=bad-cursor", "cursor"},
	} {
		status, out := env.do("GET", "/api/logs?"+tc.query, su, nil)
		if status != http.StatusBadRequest {
			t.Fatalf("%s status = %d %v, want 400", tc.query, status, out)
		}
		if data, _ := out["data"].(map[string]any); data[tc.field] == nil {
			t.Fatalf("%s field error %q missing: %v", tc.query, tc.field, out)
		}
	}

	status, _ = env.do("PATCH", "/api/settings", su, map[string]any{"logs": map[string]any{"enabled": false}})
	if status != http.StatusOK {
		t.Fatalf("disable logs status = %d", status)
	}
	if err := env.app.RecordLog(ctx, map[string]any{"level": "info", "message": "hidden probe"}); err != nil {
		t.Fatalf("RecordLog disabled: %v", err)
	}
	_, disabledLogs := env.do("GET", "/api/logs?limit=200", su, nil)
	if strings.Contains(toJSONString(disabledLogs), "hidden probe") {
		t.Fatalf("disabled logs still stored entry: %v", disabledLogs)
	}
}

func TestBackupsMetadataAPI(t *testing.T) {
	env := newEnv(t)
	su := env.loginSuperuser()
	status, out := env.do("GET", "/api/backups", su, nil)
	if status != http.StatusOK {
		t.Fatalf("GET backups = %d %v", status, out)
	}
	if out["table"] == "" || out["restoreGuidance"] == "" {
		t.Fatalf("backup response missing fields: %v", out)
	}
	if _, ok := out["backups"].([]any); !ok {
		t.Fatalf("backups is not an array: %v", out)
	}
	if out["supported"] == false && out["message"] == "" {
		t.Fatalf("unsupported backup response needs message: %v", out)
	}
}
