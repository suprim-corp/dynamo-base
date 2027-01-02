package jshooks

import (
	"context"
	"fmt"

	"github.com/dop251/goja"
)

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
	objectPrototype := vm.Get("Object").ToObject(vm).Get("prototype").ToObject(vm)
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
	for _, script := range e.scripts {
		if _, runErr := vm.RunProgram(script.program); runErr != nil {
			return fmt.Errorf("javascript hook %q: %w", script.Name, runErr)
		}
	}
	// Keep one event object for all callbacks. A callback can retain a nested
	// reference and the next callback must observe mutations through that reference.
	eventValue := toJSValue(vm, payload)
	for _, cb := range callbacks {
		value, callErr := cb.fn(goja.Undefined(), eventValue)
		if callErr != nil {
			return fmt.Errorf("javascript %s hook: %w", kind, callErr)
		}
		if value.StrictEquals(vm.ToValue(false)) {
			return fmt.Errorf("javascript %s hook cancelled", kind)
		}
		// Object returns are patches. Copy values directly inside the runtime so
		// functions and retained object references are validated only at the final export.
		if patch, ok := value.(*goja.Object); ok && patch.ClassName() == "Object" {
			object := eventValue.ToObject(vm)
			for _, key := range patch.Keys() {
				object.Set(key, patch.Get(key))
			}
		}
	}
	event, err := exportJSONMap(eventValue, objectPrototype)
	if err != nil {
		return fmt.Errorf("javascript %s hook export: %w", kind, err)
	}
	for key := range payload {
		delete(payload, key)
	}
	for key, item := range event {
		payload[key] = cloneValue(item)
	}
	return nil
}
