package jshooks

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/dop251/goja"
)

const (
	MaxScripts     = 100
	MaxScriptBytes = 1 << 20
)

type Script struct {
	Name    string
	Source  string
	program *goja.Program
}
type HookKind string

const (
	RecordPre  HookKind = "record_pre"
	RecordPost HookKind = "record_post"
	AuthPost   HookKind = "auth_post"
	Startup    HookKind = "startup"
)

// Load reads direct, regular, non-symlink *.pb.js files in lexical order.
func Load(cfg Config) (*Engine, error) {
	cfg = cfg.Normalize()
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	e := &Engine{cfg: cfg}
	if cfg.Dir == "" {
		return e, nil
	}
	entries, err := os.ReadDir(cfg.Dir)
	if err != nil {
		return nil, fmt.Errorf("read javascript hooks: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".pb.js") {
			continue
		}
		info, err := os.Lstat(filepath.Join(cfg.Dir, ent.Name()))
		if err != nil {
			return nil, fmt.Errorf("stat javascript hook %q: %w", ent.Name(), err)
		}
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		names = append(names, ent.Name())
	}
	sort.Strings(names)
	if len(names) > MaxScripts {
		return nil, fmt.Errorf("too many javascript hook scripts: %d (max %d)", len(names), MaxScripts)
	}
	e.scripts = make([]Script, 0, len(names))
	for _, name := range names {
		path := filepath.Join(cfg.Dir, name)
		info, err := os.Lstat(path)
		if err != nil {
			return nil, fmt.Errorf("stat javascript hook %q: %w", name, err)
		}
		if info.Size() > MaxScriptBytes {
			return nil, fmt.Errorf("javascript hook %q exceeds %d bytes", name, MaxScriptBytes)
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read javascript hook %q: %w", name, err)
		}
		// Compile with strict mode and retain the immutable program for each invocation.
		p, err := goja.Compile(name, string(src), true)
		if err != nil {
			return nil, fmt.Errorf("compile javascript hook %q: %w", name, err)
		}
		e.scripts = append(e.scripts, Script{Name: name, Source: string(src), program: p})
	}
	if err := e.validateScripts(); err != nil {
		return nil, err
	}
	return e, nil
}

type Engine struct {
	cfg     Config
	scripts []Script
}

func (e *Engine) Scripts() []Script {
	if e == nil {
		return nil
	}
	out := make([]Script, len(e.scripts))
	copy(out, e.scripts)
	for i := range out {
		out[i].program = nil
	}
	return out
}

type callback struct{ fn goja.Callable }

var callbackNames = map[HookKind]string{RecordPre: "onRecordPre", RecordPost: "onRecordPost", AuthPost: "onAuthPost", Startup: "onStartup"}
var callbackAliases = map[HookKind][]string{RecordPre: {"on_record_pre"}, RecordPost: {"on_record_post"}, AuthPost: {"on_auth_post"}, Startup: {"on_startup"}}

func setRegistrationGlobals(vm *goja.Runtime, target HookKind, callbacks *[]callback) {
	for registrationKind, name := range callbackNames {
		kind := registrationKind
		register := func(call goja.FunctionCall) goja.Value {
			fn, ok := goja.AssertFunction(call.Argument(0))
			if !ok {
				panic(vm.NewTypeError("hook callback must be a function"))
			}
			if callbacks != nil && kind == target {
				*callbacks = append(*callbacks, callback{fn: fn})
			}
			return goja.Undefined()
		}
		vm.Set(name, register)
		for _, alias := range callbackAliases[registrationKind] {
			vm.Set(alias, register)
		}
	}
}

func (e *Engine) validateScripts() (err error) {
	vm := goja.New()
	vm.SetMaxCallStackSize(e.cfg.MaxStack)
	ctx, cancel := context.WithTimeout(context.Background(), e.cfg.Timeout)
	defer cancel()
	interrupt := make(chan struct{})
	defer close(interrupt)
	go func() {
		select {
		case <-ctx.Done():
			vm.Interrupt(ctx.Err())
		case <-interrupt:
		}
	}()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("javascript hook validation panic: %v", r)
		}
	}()
	setRegistrationGlobals(vm, "", nil)
	for _, script := range e.scripts {
		if _, runErr := vm.RunProgram(script.program); runErr != nil {
			return fmt.Errorf("javascript hook %q: %w", script.Name, runErr)
		}
	}
	return nil
}

// Invoke creates a new runtime, evaluates all scripts, and calls callbacks for kind.
func (e *Engine) Invoke(ctx context.Context, kind HookKind, payload map[string]any) error {
	if e == nil || len(e.scripts) == 0 {
		return nil
	}
	if _, ok := callbackNames[kind]; !ok {
		return fmt.Errorf("unknown javascript hook kind %q", kind)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	_, err := e.InvokeEvent(ctx, kind, payload)
	return err
}

// InvokeEvent invokes callbacks with a detached payload and returns its
// detached mutations. The caller's payload is never exposed to JavaScript.
func (e *Engine) InvokeEvent(ctx context.Context, kind HookKind, payload map[string]any) (map[string]any, error) {
	if e == nil || len(e.scripts) == 0 {
		return cloneMap(payload), nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := callbackNames[kind]; !ok {
		return nil, fmt.Errorf("unknown javascript hook kind %q", kind)
	}
	runCtx, cancel := context.WithTimeout(ctx, e.cfg.Timeout)
	defer cancel()
	working := cloneMap(payload)
	if err := e.invoke(runCtx, kind, working); err != nil {
		return nil, err
	}
	return working, nil
}

func (e *Engine) invoke(ctx context.Context, kind HookKind, payload map[string]any) (err error) {
	vm := goja.New()
	vm.SetMaxCallStackSize(e.cfg.MaxStack)
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("javascript hook panic: %v", r)
		}
	}()
	interrupt := make(chan struct{})
	defer close(interrupt)
	go func() {
		select {
		case <-ctx.Done():
			vm.Interrupt(ctx.Err())
		case <-interrupt:
		}
	}()
	callbacks := make([]callback, 0)
	setRegistrationGlobals(vm, kind, &callbacks)
	event := cloneMap(payload)
	for _, script := range e.scripts {
		if _, runErr := vm.RunProgram(script.program); runErr != nil {
			return fmt.Errorf("javascript hook %q: %w", script.Name, runErr)
		}
	}
	// Keep one runtime object for all callbacks. Exporting it after each callback
	// preserves JavaScript deletions, including deletion of top-level event keys;
	// mutating a Go map directly cannot observe those deletions.
	eventValue := toJSValue(vm, event)
	for _, cb := range callbacks {
		value, callErr := cb.fn(goja.Undefined(), eventValue)
		if callErr != nil {
			return fmt.Errorf("javascript %s hook: %w", kind, callErr)
		}
		if canceled, ok := value.Export().(bool); ok && !canceled {
			return fmt.Errorf("javascript %s hook cancelled", kind)
		}
		if patch, ok := value.Export().(map[string]any); ok {
			object := eventValue.ToObject(vm)
			for key, item := range patch {
				object.Set(key, vm.ToValue(item))
			}
		}
		exported := make(map[string]any)
		if err := vm.ExportTo(eventValue, &exported); err != nil {
			return fmt.Errorf("javascript %s hook export: %w", kind, err)
		}
		event = exported
		eventValue = toJSValue(vm, event)
	}
	for key := range payload {
		delete(payload, key)
	}
	for key, item := range event {
		payload[key] = cloneValue(item)
	}
	return nil
}

func toJSValue(vm *goja.Runtime, value any) goja.Value {
	switch x := value.(type) {
	case map[string]any:
		obj := vm.NewObject()
		for key, item := range x {
			obj.Set(key, toJSValue(vm, item))
		}
		return obj
	case []any:
		items := make([]any, len(x))
		for i, item := range x {
			items[i] = toJSValue(vm, item)
		}
		return vm.NewArray(items...)
	default:
		return vm.ToValue(value)
	}
}

func cloneMap(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = cloneValue(value)
	}
	return out
}

func cloneValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, v := range x {
			out[k] = cloneValue(v)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, v := range x {
			out[i] = cloneValue(v)
		}
		return out
	default:
		return x
	}
}
