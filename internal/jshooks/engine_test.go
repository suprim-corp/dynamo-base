package jshooks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func writeHook(t *testing.T, dir, name, source string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestConfigNormalize(t *testing.T) {
	got := (Config{Dir: " hooks ", Timeout: 0}).Normalize()
	if got.Dir != "hooks" || got.Timeout != DefaultTimeout || got.MaxStack != DefaultMaxStack {
		t.Fatalf("normalized config = %#v", got)
	}
	got = (Config{Timeout: time.Nanosecond, MaxStack: -1}).Normalize()
	if got.Timeout != MinTimeout || got.MaxStack != DefaultMaxStack {
		t.Fatalf("low config = %#v", got)
	}
	got = (Config{Timeout: time.Hour}).Normalize()
	if got.Timeout != MaxTimeout {
		t.Fatalf("high timeout = %s", got.Timeout)
	}
}

func TestLoadOrderSymlinkAndSyntax(t *testing.T) {
	dir := t.TempDir()
	writeHook(t, dir, "z.pb.js", "onRecordPre(function() {})")
	writeHook(t, dir, "a.pb.js", "onRecordPre(function() {})")
	writeHook(t, dir, "ignore.js", "this is not javascript")
	if err := os.Symlink(filepath.Join(dir, "a.pb.js"), filepath.Join(dir, "s.pb.js")); err != nil {
		t.Fatal(err)
	}
	e, err := Load(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	got := e.Scripts()
	if len(got) != 2 || got[0].Name != "a.pb.js" || got[1].Name != "z.pb.js" {
		t.Fatalf("scripts = %#v", got)
	}
	writeHook(t, dir, "bad.pb.js", "onRecordPre(")
	if _, err := Load(Config{Dir: dir}); err == nil || !strings.Contains(err.Error(), "compile") {
		t.Fatalf("syntax error = %v", err)
	}
}

func TestLoadLimits(t *testing.T) {
	dir := t.TempDir()
	writeHook(t, dir, "large.pb.js", strings.Repeat("x", MaxScriptBytes+1))
	if _, err := Load(Config{Dir: dir}); err == nil {
		t.Fatal("large script accepted")
	}
	os.Remove(filepath.Join(dir, "large.pb.js"))
	for i := range MaxScripts + 1 {
		writeHook(t, dir, fmt.Sprintf("%03d.pb.js", i), "")
	}
	if _, err := Load(Config{Dir: dir}); err == nil {
		t.Fatal("script count limit accepted")
	}
}

func TestLoadExposesAllRegistrationGlobalsDuringEvaluation(t *testing.T) {
	dir := t.TempDir()
	writeHook(t, dir, "globals.pb.js", `
		if (typeof onRecordPre !== "function" || typeof on_record_pre !== "function" ||
			typeof onRecordPost !== "function" || typeof on_record_post !== "function" ||
			typeof onAuthPost !== "function" || typeof on_auth_post !== "function" ||
			typeof onStartup !== "function" || typeof on_startup !== "function") {
			throw Error("missing registration global")
		}
		onRecordPre(function() { throw Error("callback ran") })
	`)
	e, err := Load(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	payload := map[string]any{}
	if err := e.Invoke(context.Background(), RecordPre, payload); err == nil || !strings.Contains(err.Error(), "callback ran") {
		t.Fatalf("callback registered during evaluation = %v", err)
	}
}

func TestLoadRejectsTopLevelExecutionError(t *testing.T) {
	dir := t.TempDir()
	writeHook(t, dir, "runtime-error.pb.js", `throw Error("top-level failure")`)
	if _, err := Load(Config{Dir: dir}); err == nil || !strings.Contains(err.Error(), "top-level failure") {
		t.Fatalf("top-level execution error = %v", err)
	}
}

func TestInvokeTimeoutAndCancel(t *testing.T) {
	dir := t.TempDir()
	writeHook(t, dir, "loop.pb.js", "onRecordPre(function() { for (;;) {} })")
	e, err := Load(Config{Dir: dir, Timeout: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := e.Invoke(context.Background(), RecordPre, nil); err == nil || time.Since(start) > time.Second {
		t.Fatalf("timeout error=%v duration=%s", err, time.Since(start))
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := e.Invoke(ctx, RecordPre, nil); err == nil {
		t.Fatal("cancel ignored")
	}
}

func TestInvokeSandboxCopyIsolation(t *testing.T) {
	dir := t.TempDir()
	writeHook(t, dir, "safe.pb.js", `onRecordPre(function(p) {
		if (typeof process !== "undefined" || typeof require !== "undefined" || typeof app !== "undefined") throw Error("sandbox escape");
		p.nested.value = 99;
	})`)
	e, err := Load(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	payload := map[string]any{"nested": map[string]any{"value": 1}}
	if err := e.Invoke(context.Background(), RecordPre, payload); err != nil {
		t.Fatal(err)
	}
	if payload["nested"].(map[string]any)["value"] != 1 {
		t.Fatal("payload was mutated")
	}
}

func TestInvokeEventReturnsPatchWithoutMutatingInput(t *testing.T) {
	dir := t.TempDir()
	writeHook(t, dir, "patch.pb.js", `onRecordPre(function(p) { p.record.title = "changed"; })`)
	e, err := Load(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	input := map[string]any{"record": map[string]any{"title": "original"}}
	got, err := e.InvokeEvent(context.Background(), RecordPre, input)
	if err != nil {
		t.Fatal(err)
	}
	if got["record"].(map[string]any)["title"] != "changed" {
		t.Fatalf("patch = %#v", got)
	}
	if input["record"].(map[string]any)["title"] != "original" {
		t.Fatal("input mutated")
	}
}

func TestInvokeConcurrentFreshRuntime(t *testing.T) {
	dir := t.TempDir()
	writeHook(t, dir, "counter.pb.js", `var n = 0; onRecordPre(function(p) { n++; p.n = n; })`)
	e, err := Load(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p := map[string]any{}
			if err := e.Invoke(context.Background(), RecordPre, p); err != nil {
				t.Error(err)
			}
			if p["n"] != nil {
				t.Error("script mutation escaped")
			}
		}()
	}
	wg.Wait()
}

func TestInvokePanicRecovery(t *testing.T) {
	dir := t.TempDir()
	writeHook(t, dir, "panic.pb.js", "onRecordPre(function() { throw Error('boom') })")
	e, err := Load(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Invoke(context.Background(), RecordPre, nil); err == nil || errors.Is(err, context.Canceled) {
		t.Fatalf("panic error = %v", err)
	}
}
