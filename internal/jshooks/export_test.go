package jshooks

import (
	"context"
	"strings"
	"testing"
)

func TestInvokeAcceptsNestedPlainObjectAfterEventPrototypeMutation(t *testing.T) {
	dir := t.TempDir()
	writeHook(t, dir, "prototype.pb.js", `onRecordPre(function(event) {
		Object.setPrototypeOf(event, null);
		event.nested = {value: 1};
	});`)
	e, err := Load(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.InvokeEvent(context.Background(), RecordPre, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if got["nested"].(map[string]any)["value"] != int64(1) {
		t.Fatalf("nested value = %#v", got["nested"])
	}
}

func TestInvokeReadsGetterOnce(t *testing.T) {
	dir := t.TempDir()
	writeHook(t, dir, "getter.pb.js", `onRecordPre(function(event) {
		var reads = 0;
		Object.defineProperty(event, "value", {enumerable: true, get: function() {
			reads++;
			if (reads > 1) throw Error("getter called repeatedly");
			return 7;
		}});
	});`)
	e, err := Load(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.InvokeEvent(context.Background(), RecordPre, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if got["value"] != int64(7) {
		t.Fatalf("value = %#v", got["value"])
	}
}

func TestInvokeRejectsProxy(t *testing.T) {
	dir := t.TempDir()
	writeHook(t, dir, "proxy.pb.js", `onRecordPre(function(event) { event.value = new Proxy({}, {}); });`)
	e, err := Load(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.InvokeEvent(context.Background(), RecordPre, map[string]any{}); err == nil || !strings.Contains(err.Error(), "not JSON") {
		t.Fatalf("proxy error = %v", err)
	}
}

func TestInvokeRejectsCyclicEvent(t *testing.T) {
	dir := t.TempDir()
	writeHook(t, dir, "cycle.pb.js", `onRecordPre(function(event) { event.self = event; });`)
	e, err := Load(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.InvokeEvent(context.Background(), RecordPre, map[string]any{}); err == nil || !strings.Contains(err.Error(), "cyclic") {
		t.Fatalf("cycle error = %v", err)
	}
}

func TestInvokeRejectsNonJSONObjects(t *testing.T) {
	cases := []struct {
		name    string
		snippet string
		want    string
	}{
		{"function", "event.value = function() {};", "Function"},
		{"date", "event.value = new Date();", "Date"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeHook(t, dir, "invalid.pb.js", "onRecordPre(function(event) { "+tc.snippet+" });")
			e, err := Load(Config{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := e.InvokeEvent(context.Background(), RecordPre, map[string]any{}); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("%s error = %v", tc.name, err)
			}
		})
	}
}

func TestInvokeRetainsNestedReferenceAcrossCallbacks(t *testing.T) {
	dir := t.TempDir()
	writeHook(t, dir, "retained.pb.js", `
		var retained;
		onRecordPre(function(event) {
			retained = event.nested;
			retained.value = 2;
		});
		onRecordPre(function(event) {
			retained.value += 1;
			if (event.nested.value !== 3) throw Error("reference was replaced");
		});`)
	e, err := Load(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.InvokeEvent(context.Background(), RecordPre, map[string]any{
		"nested": map[string]any{"value": 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got["nested"].(map[string]any)["value"] != int64(3) {
		t.Fatalf("nested value = %#v", got["nested"])
	}
}

func TestInvokeRejectsSparseArraysAndExoticObjects(t *testing.T) {
	cases := []struct {
		name    string
		snippet string
		want    string
	}{
		{"sparse array", "event.value = new Array(2); event.value[1] = 1;", "array index 0"},
		{"map", "event.value = new Map();", "not JSON"},
		{"spoofed map", "event.value = new Map(); Object.setPrototypeOf(event.value, Object.prototype);", "not JSON"},
		{"set", "event.value = new Set();", "not JSON"},
		{"spoofed set", "event.value = new Set(); Object.setPrototypeOf(event.value, Object.prototype);", "not JSON"},
		{"weak map", "event.value = new WeakMap();", "not JSON"},
		{"promise", "event.value = Promise.resolve(1);", "not JSON"},
		{"spoofed promise", "event.value = Promise.resolve(1); Object.setPrototypeOf(event.value, Object.prototype);", "not JSON"},
		{"typed array", "event.value = new Uint8Array(1);", "not JSON"},
		{"spoofed typed array", "event.value = new Uint8Array(1); Object.setPrototypeOf(event.value, Object.prototype);", "not JSON"},
		{"class instance", "class Thing {}; event.value = new Thing();", "not JSON"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeHook(t, dir, "invalid.pb.js", "onRecordPre(function(event) { "+tc.snippet+" });")
			e, err := Load(Config{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := e.InvokeEvent(context.Background(), RecordPre, map[string]any{}); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("%s error = %v", tc.name, err)
			}
		})
	}
}

func TestInvokeAllowsSharedReferenceDAG(t *testing.T) {
	dir := t.TempDir()
	writeHook(t, dir, "shared.pb.js", `onRecordPre(function(event) {
		var shared = {value: 1};
		event.left = shared;
		event.right = shared;
	});`)
	e, err := Load(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.InvokeEvent(context.Background(), RecordPre, map[string]any{}); err != nil {
		t.Fatalf("shared reference error = %v", err)
	}
}
