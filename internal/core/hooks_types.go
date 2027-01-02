package core

import (
	"context"
	"sync"
	"sync/atomic"
)

type RecordOperation string

const (
	RecordCreate RecordOperation = "create"
	RecordUpdate RecordOperation = "update"
	RecordDelete RecordOperation = "delete"
)

type HookPhase string

const (
	HookPre  HookPhase = "pre"
	HookPost HookPhase = "post"
)

type HookContext struct {
	Record     map[string]any
	Previous   map[string]any
	Actor      *Actor
	Collection map[string]any
	Operation  RecordOperation
	App        *App
}
type RecordHook func(context.Context, *HookContext) error
type HookID uint64
type registeredHook struct {
	id    HookID
	phase HookPhase
	fn    RecordHook
}
type HookRegistry struct {
	mu     sync.RWMutex
	nextID uint64
	hooks  map[RecordOperation][]registeredHook
}

func NewHookRegistry() *HookRegistry {
	return &HookRegistry{hooks: make(map[RecordOperation][]registeredHook)}
}
func (r *HookRegistry) Register(op RecordOperation, phase HookPhase, fn RecordHook) HookID {
	if r == nil || fn == nil || (op != RecordCreate && op != RecordUpdate && op != RecordDelete) || (phase != HookPre && phase != HookPost) {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	id := HookID(atomic.AddUint64(&r.nextID, 1))
	cp := cloneHookMap(r.hooks)
	cp[op] = append(cp[op], registeredHook{id, phase, fn})
	r.hooks = cp
	return id
}
func (r *HookRegistry) Unregister(id HookID) {
	if r == nil || id == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := make(map[RecordOperation][]registeredHook, len(r.hooks))
	for op, hs := range r.hooks {
		kept := make([]registeredHook, 0, len(hs))
		for _, h := range hs {
			if h.id != id {
				kept = append(kept, h)
			}
		}
		if len(kept) > 0 {
			cp[op] = kept
		}
	}
	r.hooks = cp
}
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
	for op, hs := range in {
		out[op] = append([]registeredHook(nil), hs...)
	}
	return out
}
