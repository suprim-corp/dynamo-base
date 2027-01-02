package core

import (
	"context"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"
)

// RecordOperation identifies the record write that triggered a hook.
type RecordOperation string

const (
	RecordCreate RecordOperation = "create"
	RecordUpdate RecordOperation = "update"
	RecordDelete RecordOperation = "delete"
)

// HookPhase identifies whether a hook runs before or after a committed write.
type HookPhase string

const (
	HookPre  HookPhase = "pre"
	HookPost HookPhase = "post"
)

// HookContext is the data passed to a record lifecycle hook. Pre hooks may
// mutate Record. Post hooks receive the same shape, but their mutations are
// discarded. Records and the actor are detached from application state and
// never contain password or tokenKey values.
type HookContext struct {
	Record     map[string]any
	Previous   map[string]any
	Actor      *Actor
	Collection map[string]any
	Operation  RecordOperation
	App        *App
}

// RecordHook is a typed record lifecycle callback.
type RecordHook func(context.Context, *HookContext) error

// HookID identifies one registered callback.
type HookID uint64

type registeredHook struct {
	id    HookID
	phase HookPhase
	fn    RecordHook
}

// HookRegistry stores callbacks in registration order. Registration replaces
// the internal slice rather than changing a slice currently being invoked.
type HookRegistry struct {
	mu     sync.RWMutex
	nextID uint64
	hooks  map[RecordOperation][]registeredHook
}

func NewHookRegistry() *HookRegistry {
	return &HookRegistry{hooks: make(map[RecordOperation][]registeredHook)}
}

// Register appends a callback and returns its handle for Unregister.
func (r *HookRegistry) Register(op RecordOperation, phase HookPhase, fn RecordHook) HookID {
	if r == nil || fn == nil || (op != RecordCreate && op != RecordUpdate && op != RecordDelete) || (phase != HookPre && phase != HookPost) {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	id := HookID(atomic.AddUint64(&r.nextID, 1))
	copyMap := cloneHookMap(r.hooks)
	copyMap[op] = append(copyMap[op], registeredHook{id: id, phase: phase, fn: fn})
	r.hooks = copyMap
	return id
}

// Unregister removes a callback. It is safe to call repeatedly or with 0.
func (r *HookRegistry) Unregister(id HookID) {
	if r == nil || id == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	copyMap := make(map[RecordOperation][]registeredHook, len(r.hooks))
	for op, hooks := range r.hooks {
		kept := make([]registeredHook, 0, len(hooks))
		for _, hook := range hooks {
			if hook.id != id {
				kept = append(kept, hook)
			}
		}
		if len(kept) != 0 {
			copyMap[op] = kept
		}
	}
	r.hooks = copyMap
}

// Snapshot returns an immutable registration snapshot for one operation.
func (r *HookRegistry) Snapshot(op RecordOperation) []registeredHook {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]registeredHook(nil), r.hooks[op]...)
}

func cloneHookMap(in map[RecordOperation][]registeredHook) map[RecordOperation][]registeredHook {
	out := make(map[RecordOperation][]registeredHook, len(in))
	for op, hooks := range in {
		out[op] = append([]registeredHook(nil), hooks...)
	}
	return out
}

// SetHooks replaces the app's registry with a registration snapshot.
func (a *App) SetHooks(registry *HookRegistry) {
	if registry == nil {
		registry = NewHookRegistry()
	}
	a.hooks = registry
}

// Hooks returns the app's current hook registry.
func (a *App) Hooks() *HookRegistry {
	if a.hooks == nil {
		a.hooks = NewHookRegistry()
	}
	return a.hooks
}

// RegisterHook registers a callback on the app and returns its handle.
func (a *App) RegisterHook(op RecordOperation, phase HookPhase, fn RecordHook) HookID {
	return a.Hooks().Register(op, phase, fn)
}

// UnregisterHook removes a callback from the app.
func (a *App) UnregisterHook(id HookID) {
	a.Hooks().Unregister(id)
}

func (a *App) runPreHooks(ctx context.Context, op RecordOperation, col, rec, previous map[string]any, actor *Actor) (map[string]any, error) {
	if hookGuarded(ctx) {
		return rec, nil
	}
	for _, hook := range a.Hooks().Snapshot(op) {
		if hook.phase != HookPre {
			continue
		}
		event := &HookContext{Record: redactRecord(rec), Previous: redactRecord(previous), Actor: cloneActor(actor), Collection: redactCollection(col), Operation: op, App: a}
		if err := callHook(ctxWithHookGuard(ctx), hook.fn, event); err != nil {
			return nil, err
		}
		rec = mergeHookRecord(rec, event.Record)
	}
	return rec, nil
}

func (a *App) runPostHooks(ctx context.Context, op RecordOperation, col, rec, previous map[string]any, actor *Actor) {
	if hookGuarded(ctx) {
		return
	}
	hooks := a.Hooks().Snapshot(op)
	if len(hooks) == 0 {
		return
	}
	for _, hook := range hooks {
		if hook.phase != HookPost {
			continue
		}
		event := &HookContext{Record: redactRecord(rec), Previous: redactRecord(previous), Actor: cloneActor(actor), Collection: redactCollection(col), Operation: op, App: a}
		callCtx, cancel := context.WithTimeout(ctxWithHookGuard(ctx), 5*time.Second)
		err := callHook(callCtx, hook.fn, event)
		cancel()
		if err != nil {
			log.Printf("record %s post hook failed: %v", op, err)
		}
	}
}

type hookGuardKey struct{}

func hookGuarded(ctx context.Context) bool {
	v, _ := ctx.Value(hookGuardKey{}).(bool)
	return v
}

func ctxWithHookGuard(ctx context.Context) context.Context {
	return context.WithValue(ctx, hookGuardKey{}, true)
}

func callHook(ctx context.Context, fn RecordHook, event *HookContext) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("record hook panic: %v", recovered)
		}
	}()
	return fn(ctx, event)
}

func cloneActor(actor *Actor) *Actor {
	if actor == nil {
		return nil
	}
	return &Actor{Record: redactRecord(actor.Record), Collection: redactCollection(actor.Collection), IsSuperuser: actor.IsSuperuser}
}

func redactCollection(col map[string]any) map[string]any {
	out := deepCloneMap(col)
	if authToken, ok := out["authToken"].(map[string]any); ok {
		delete(authToken, "secret")
	}
	if oauth2, ok := out["oauth2"].(map[string]any); ok {
		delete(oauth2, "clientSecret")
		if providers, ok := oauth2["providers"].([]any); ok {
			for _, provider := range providers {
				if p, ok := provider.(map[string]any); ok {
					delete(p, "clientSecret")
				}
			}
		}
	}
	return out
}

func mergeHookRecord(original, hooked map[string]any) map[string]any {
	out := deepCloneMap(original)
	for k, v := range hooked {
		if k == "password" || k == "tokenKey" || k == "id" || k == "created" || k == "updated" || k == "collectionId" || k == "collectionName" {
			continue
		}
		out[k] = deepCloneValue(v)
	}
	return out
}
