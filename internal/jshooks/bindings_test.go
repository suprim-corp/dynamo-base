package jshooks

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/suprim-corp/dynamo-base/internal/core"
)

func TestBindRecordPreMutatesDetachedRecord(t *testing.T) {
	dir := t.TempDir()
	script := `"use strict"; onRecordPre(function(event) { event.record.title = "from-js"; });`
	if err := os.WriteFile(dir+"/01.pb.js", []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	engine, err := Load(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	app := core.New(nil)
	if err := Bind(app, engine); err != nil {
		t.Fatal(err)
	}
	regs := app.Hooks().Snapshot(core.RecordCreate)
	if len(regs) != 2 {
		t.Fatalf("record registrations = %d, want 2", len(regs))
	}
	event := &core.HookContext{Record: map[string]any{"title": "before"}, Operation: core.RecordCreate}
	if err := regs[0].Callback(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	if event.Record["title"] != "from-js" {
		t.Fatalf("record title = %#v", event.Record["title"])
	}
}

func TestBindRecordPreCancellation(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/01.pb.js", []byte(`onRecordPre(function() { return false; });`), 0600); err != nil {
		t.Fatal(err)
	}
	engine, err := Load(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	app := core.New(nil)
	if err := Bind(app, engine); err != nil {
		t.Fatal(err)
	}
	hook := app.Hooks().Snapshot(core.RecordCreate)[0].Callback
	err = hook(context.Background(), &core.HookContext{Record: map[string]any{}})
	if err == nil || !strings.Contains(err.Error(), "cancelled") {
		t.Fatalf("cancellation error = %v", err)
	}
}

func TestBindRecordPrePropagatesNestedArrayMutationsAndDeletedKeys(t *testing.T) {
	dir := t.TempDir()
	script := `"use strict"; onRecordPre(function(event) {
		event.record.items[0].name = "changed";
		event.record.items.push({name: "added"});
		delete event.record.removeMe;
	});`
	if err := os.WriteFile(dir+"/01.pb.js", []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	engine, err := Load(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	app := core.New(nil)
	if err := Bind(app, engine); err != nil {
		t.Fatal(err)
	}
	original := map[string]any{
		"items":    []any{map[string]any{"name": "before"}},
		"removeMe": true,
	}
	event := &core.HookContext{Record: cloneMap(original), Operation: core.RecordCreate}
	if err := app.Hooks().Snapshot(core.RecordCreate)[0].Callback(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	items, ok := event.Record["items"].([]any)
	if !ok || len(items) != 2 {
		t.Fatalf("items = %#v", event.Record["items"])
	}
	if items[0].(map[string]any)["name"] != "changed" || items[1].(map[string]any)["name"] != "added" {
		t.Fatalf("nested items = %#v", items)
	}
	if _, ok := event.Record["removeMe"]; ok {
		t.Fatalf("deleted key survived: %#v", event.Record)
	}
	if original["items"].([]any)[0].(map[string]any)["name"] != "before" {
		t.Fatalf("input was mutated: %#v", original)
	}
}

func TestBindRecordActorPayloadIsDetachedAndRedacted(t *testing.T) {
	dir := t.TempDir()
	script := `onRecordPre(function(event) {
		if (!event.actor || event.actor.isSuperuser !== true) throw Error("missing actor");
		if (event.actor.record.password !== undefined || event.actor.record.tokenKey !== undefined) throw Error("secret leaked");
		event.actor.record.name = "changed";
		event.collection.name = "changed";
	});`
	if err := os.WriteFile(dir+"/01.pb.js", []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	engine, err := Load(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	app := core.New(nil)
	if err := Bind(app, engine); err != nil {
		t.Fatal(err)
	}
	event := &core.HookContext{
		Record: map[string]any{"title": "visible"},
		Actor: &core.Actor{
			Record:      map[string]any{"name": "actor", "password": "secret", "tokenKey": "token"},
			Collection:  map[string]any{"name": "users"},
			IsSuperuser: true,
		},
		Collection: map[string]any{"name": "posts"},
		Operation:  core.RecordCreate,
	}
	if err := app.Hooks().Snapshot(core.RecordCreate)[0].Callback(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	if event.Actor.Record["name"] != "actor" {
		t.Fatalf("actor record mutated = %#v", event.Actor.Record)
	}
	if event.Collection["name"] != "posts" {
		t.Fatalf("collection mutated = %#v", event.Collection)
	}
}

func TestBindRejectsNilInputs(t *testing.T) {
	if err := Bind(nil, nil); err == nil {
		t.Fatal("Bind(nil, nil) returned nil")
	}
	if err := Bind(core.New(nil), nil); err == nil {
		t.Fatal("Bind(app, nil) returned nil")
	}
}
