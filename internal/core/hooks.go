package core

import (
	"context"
	"log"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// SetHooks replaces the app's registry with a registration snapshot.
func (a *App) SetHooks(registry *HookRegistry) {
	if registry == nil {
		registry = NewHookRegistry()
	}
	if a.hooksMu == nil {
		return
	}
	a.hooksMu.Lock()
	defer a.hooksMu.Unlock()
	a.hooks = registry
}

// Hooks returns the app's current hook registry.
func (a *App) Hooks() *HookRegistry {
	if a.hooksMu == nil {
		return NewHookRegistry()
	}
	a.hooksMu.Lock()
	defer a.hooksMu.Unlock()
	if a.hooks == nil {
		a.hooks = NewHookRegistry()
	}
	return a.hooks
}

// RegisterHook registers a callback on the app and returns its handle.
func (a *App) RegisterHook(op RecordOperation, phase HookPhase, fn RecordHook) HookID {
	return a.Hooks().Register(op, phase, fn)
}

func (a *App) hookSnapshot(op RecordOperation) []HookRegistration {
	if a.hooksMu == nil {
		return nil
	}
	a.hooksMu.RLock()
	registry := a.hooks
	a.hooksMu.RUnlock()
	return registry.Snapshot(op)
}

// UnregisterHook removes a callback from the app.
func (a *App) UnregisterHook(id HookID) {
	a.Hooks().Unregister(id)
}

func (a *App) runPreHooks(ctx context.Context, op RecordOperation, col, rec, previous map[string]any, actor *Actor) (map[string]any, error) {
	if hookGuarded(ctx) {
		return rec, nil
	}
	for _, hook := range a.hookSnapshot(op) {
		if hook.Phase != HookPre {
			continue
		}
		original := deepCloneMap(rec)
		event := &HookContext{Record: redactRecord(col, rec), Previous: redactRecord(col, previous), Actor: cloneActor(actor, col), Collection: redactCollection(col), Operation: op}
		callCtx, cancel := context.WithTimeout(ctxWithHookGuard(ctx), 5*time.Second)
		err := callHook(callCtx, hook.Callback, event)
		cancel()
		if err != nil {
			return nil, err
		}
		rec = mergeHookRecord(col, rec, event.Record)
		validated, err := validateHookRecordWithOriginal(col, rec, original)
		if err != nil {
			return nil, err
		}
		rec = validated
	}
	return rec, nil
}

func hookFieldType(col map[string]any, name string) string {
	for _, field := range collectionFields(col) {
		if field.Name == name {
			return field.Type
		}
	}
	return ""
}

func hookPasswordHash(value any) bool {
	s, ok := value.(string)
	if !ok {
		return false
	}
	_, err := bcrypt.Cost([]byte(s))
	return err == nil
}

func validateHookRecord(col, rec map[string]any) (map[string]any, error) {
	return validateHookRecordWithOriginal(col, rec, nil)
}

func validateHookRecordWithOriginal(col, rec, original map[string]any) (map[string]any, error) {
	if rec == nil {
		return nil, &ValidationError{Fields: map[string]string{"record": "Invalid record."}}
	}
	fields := collectionFields(col)
	known := make(map[string]bool, len(fields)+5)
	for _, f := range fields {
		known[f.Name] = true
	}
	for _, name := range []string{"id", "created", "updated", "collectionId", "collectionName"} {
		known[name] = true
	}
	for key := range rec {
		if !known[key] {
			return nil, &ValidationError{Fields: map[string]string{key: "Unknown or invalid field."}}
		}
	}
	body := make(map[string]any, len(rec))
	for key, value := range rec {
		switch key {
		case "id", "created", "updated", "collectionId", "collectionName":
		default:
			if hookFieldType(col, key) == "password" && ((original != nil && value == original[key]) || (original == nil && hookPasswordHash(value))) {
				continue
			}
			body[key] = value
		}
	}
	prepared, err := prepareRecordFiles(col, rec, body, nil, false)
	if err != nil {
		return nil, err
	}
	validated, err := buildRecordWithFiles(col, rec, prepared.Body, false, prepared.Values)
	if err != nil {
		return nil, err
	}
	for _, key := range []string{"id", "created", "collectionId", "collectionName"} {
		validated[key] = rec[key]
	}
	if collectionIsAuth(col) && strVal(rec, "email") == strVal(validated, "email") {
		validated["verified"], validated["tokenKey"], validated["emailVisibility"] = rec["verified"], rec["tokenKey"], rec["emailVisibility"]
	}
	return validated, nil
}

func (a *App) runPostHooks(ctx context.Context, op RecordOperation, col, rec, previous map[string]any, actor *Actor) {
	if hookGuarded(ctx) {
		return
	}
	hooks := a.hookSnapshot(op)
	if len(hooks) == 0 {
		return
	}
	for _, hook := range hooks {
		if hook.Phase != HookPost {
			continue
		}
		event := &HookContext{Record: redactRecord(col, rec), Previous: redactRecord(col, previous), Actor: cloneActor(actor, col), Collection: redactCollection(col), Operation: op}
		callCtx, cancel := context.WithTimeout(ctxWithHookGuard(ctx), 5*time.Second)
		err := callHook(callCtx, hook.Callback, event)
		cancel()
		if err != nil {
			log.Printf("record %s post hook failed: %v", op, err)
		}
	}
}
