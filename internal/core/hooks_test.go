package core_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/suprim-corp/dynamo-base/internal/core"
	"github.com/suprim-corp/dynamo-base/internal/store"
	"github.com/suprim-corp/dynamo-base/internal/testdynamo"
)

func hookCollection(t *testing.T, app *core.App, name string) map[string]any {
	t.Helper()
	col, err := app.CreateCollection(context.Background(), map[string]any{
		"name": name, "type": "base", "listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
		"fields": []any{
			map[string]any{"name": "title", "type": "text", "required": true},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return col
}

func TestHookRegistryOrdering(t *testing.T) {
	d := testdynamo.New(t, "dynamo_base_core_hooks_registry")
	app := core.New(d)
	col := hookCollection(t, app, "hooks_registry")
	r := core.NewHookRegistry()
	var got []int
	for _, n := range []int{1, 2, 3} {
		n := n
		r.Register(core.RecordCreate, core.HookPre, func(context.Context, *core.HookContext) error { got = append(got, n); return nil })
	}
	if snapshot := r.Snapshot(core.RecordCreate); len(snapshot) != 3 {
		t.Fatalf("registration count = %d", len(snapshot))
	}
	app.SetHooks(r)
	if _, err := app.CreateRecord(context.Background(), col, map[string]any{"title": "ordered"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Join([]string{strconv.Itoa(got[0]), strconv.Itoa(got[1]), strconv.Itoa(got[2])}, ",") != "1,2,3" {
		t.Fatalf("callback order = %v, want [1 2 3]", got)
	}
}

func TestHooksPreMutationValidationCancelPanicAndRecursion(t *testing.T) {
	d := testdynamo.New(t, "dynamo_base_core_hooks_pre")
	app := core.New(d)
	col := hookCollection(t, app, "hooks_pre")
	ctx := context.Background()
	var calls int
	var nestedErr error
	app.RegisterHook(core.RecordCreate, core.HookPre, func(ctx context.Context, e *core.HookContext) error {
		calls++
		e.Record["title"] = "mutated"
		// The callback can retain the app, but a nested write using the hook
		// context must not invoke this callback again.
		_, nestedErr = app.CreateRecord(ctx, col, map[string]any{"title": "nested"}, nil, nil)
		return nil
	})
	created, err := app.CreateRecord(ctx, col, map[string]any{"title": "original"}, nil, nil)
	if err != nil || nestedErr != nil || created["title"] != "mutated" || calls != 1 {
		t.Fatalf("create=%v err=%v nested=%v calls=%d", created, err, nestedErr, calls)
	}

	app.RegisterHook(core.RecordCreate, core.HookPre, func(context.Context, *core.HookContext) error { return errors.New("cancel") })
	if _, err := app.CreateRecord(ctx, col, map[string]any{"title": "cancelled"}, nil, nil); err == nil || !strings.Contains(err.Error(), "cancel") {
		t.Fatalf("cancel err=%v", err)
	}

	app2 := core.New(d)
	col2 := hookCollection(t, app2, "hooks_panic")
	app2.RegisterHook(core.RecordCreate, core.HookPre, func(context.Context, *core.HookContext) error { panic("boom") })
	if _, err := app2.CreateRecord(ctx, col2, map[string]any{"title": "x"}, nil, nil); err == nil || !strings.Contains(err.Error(), "panic") {
		t.Fatalf("panic err=%v", err)
	}
}

func TestHooksRedactAndPostErrorIgnored(t *testing.T) {
	d := testdynamo.New(t, "dynamo_base_core_hooks_redact")
	app := core.New(d)
	col, err := app.CreateCollection(context.Background(), map[string]any{
		"name": "hooks_auth", "type": "auth", "listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
	})
	if err != nil {
		t.Fatal(err)
	}
	var seen bool
	app.RegisterHook(core.RecordCreate, core.HookPre, func(_ context.Context, e *core.HookContext) error {
		_, p := e.Record["password"]
		_, k := e.Record["tokenKey"]
		seen = !p && !k
		return nil
	})
	app.RegisterHook(core.RecordCreate, core.HookPost, func(_ context.Context, e *core.HookContext) error {
		e.Record["title"] = "discard"
		return errors.New("post")
	})
	_, err = app.CreateRecord(context.Background(), col, map[string]any{"email": "a@example.com", "password": "password123", "passwordConfirm": "password123"}, nil, nil)
	if err != nil || !seen {
		t.Fatalf("auth create err=%v redacted=%v", err, seen)
	}
	if _, err := d.GetRecord(context.Background(), col["id"].(string), "missing"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestBatchPostHooksRunOnlyAfterCommit(t *testing.T) {
	d := testdynamo.New(t, "dynamo_base_core_hooks_batch")
	app := core.New(d)
	col := hookCollection(t, app, "hooks_batch")
	var mu sync.Mutex
	posts := 0
	app.RegisterHook(core.RecordCreate, core.HookPost, func(context.Context, *core.HookContext) error { mu.Lock(); posts++; mu.Unlock(); return nil })
	_, err := app.ExecuteBatch(context.Background(), []core.BatchRequest{{Action: core.BatchCreate, Collection: col["name"].(string), Body: map[string]any{"title": "ok"}}, {Action: core.BatchUpdate, Collection: col["name"].(string), ID: "missing", Body: map[string]any{"title": "bad"}}}, &core.Actor{IsSuperuser: true})
	if err == nil {
		t.Fatal("expected batch failure")
	}
	mu.Lock()
	defer mu.Unlock()
	if posts != 0 {
		t.Fatalf("post hooks ran before commit: %d", posts)
	}
}

func TestHookLifecycleOrderingAndValidation(t *testing.T) {
	d := testdynamo.New(t, "dynamo_base_core_hooks_order")
	app := core.New(d)
	col := hookCollection(t, app, "hooks_order")
	ctx := context.Background()
	var mu sync.Mutex
	var got []string
	appendEvent := func(name string) { mu.Lock(); got = append(got, name); mu.Unlock() }
	app.RegisterHook(core.RecordCreate, core.HookPre, func(context.Context, *core.HookContext) error { appendEvent("create-pre"); return nil })
	app.RegisterHook(core.RecordCreate, core.HookPost, func(context.Context, *core.HookContext) error { appendEvent("create-post"); return nil })
	app.RegisterHook(core.RecordUpdate, core.HookPre, func(context.Context, *core.HookContext) error { appendEvent("update-pre"); return nil })
	app.RegisterHook(core.RecordUpdate, core.HookPost, func(context.Context, *core.HookContext) error { appendEvent("update-post"); return nil })
	app.RegisterHook(core.RecordDelete, core.HookPre, func(context.Context, *core.HookContext) error { appendEvent("delete-pre"); return nil })
	app.RegisterHook(core.RecordDelete, core.HookPost, func(context.Context, *core.HookContext) error { appendEvent("delete-post"); return nil })
	rec, err := app.CreateRecord(ctx, col, map[string]any{"title": "one"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = app.UpdateRecord(ctx, col, rec["id"].(string), map[string]any{"title": "two"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err = app.DeleteRecord(ctx, col, rec["id"].(string), nil); err != nil {
		t.Fatal(err)
	}
	want := []string{"create-pre", "create-post", "update-pre", "update-post", "delete-pre", "delete-post"}
	mu.Lock()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("hook order = %v, want %v", got, want)
	}
	mu.Unlock()
	if _, err = app.CreateRecord(ctx, col, map[string]any{"title": "ok", "unexpected": true}, nil, nil); err == nil {
		t.Fatal("expected hook validation error")
	}
}

func TestBatchPostHooksRunAfterSuccessfulCommit(t *testing.T) {
	d := testdynamo.New(t, "dynamo_base_core_hooks_batch_success")
	app := core.New(d)
	col := hookCollection(t, app, "hooks_batch_success")
	var mu sync.Mutex
	posts := 0
	app.RegisterHook(core.RecordCreate, core.HookPost, func(context.Context, *core.HookContext) error { mu.Lock(); posts++; mu.Unlock(); return nil })
	_, err := app.ExecuteBatch(context.Background(), []core.BatchRequest{
		{Action: core.BatchCreate, Collection: col["name"].(string), Body: map[string]any{"title": "one"}},
		{Action: core.BatchCreate, Collection: col["name"].(string), Body: map[string]any{"title": "two"}},
	}, &core.Actor{IsSuperuser: true})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if posts != 2 {
		t.Fatalf("successful batch post hooks = %d, want 2", posts)
	}
}
