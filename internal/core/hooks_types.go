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
}
type RecordHook func(context.Context, *HookContext) error

// StartupHookContext contains the non-secret runtime configuration snapshot
// available to startup hooks.
type StartupHookContext struct {
	Config map[string]any
}

// StartupContext is kept as the concise name for startup hook callbacks.
type StartupContext = StartupHookContext

// StartupHook runs during App.Start. Returning an error aborts startup.
type StartupHook func(context.Context, *StartupHookContext) error

// StartupHookRegistration is one callback in a startup registry snapshot.
type StartupHookRegistration struct {
	ID       HookID
	Callback StartupHook
}

// StartupHookRegistry stores startup callbacks in registration order.
type StartupHookRegistry struct {
	mu     sync.RWMutex
	nextID uint64
	hooks  []StartupHookRegistration
}

func NewStartupHookRegistry() *StartupHookRegistry {
	return &StartupHookRegistry{}
}

func (r *StartupHookRegistry) Register(fn StartupHook) HookID {
	if r == nil || fn == nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	id := HookID(atomic.AddUint64(&r.nextID, 1))
	r.hooks = append(r.hooks, StartupHookRegistration{ID: id, Callback: fn})
	return id
}

func (r *StartupHookRegistry) Unregister(id HookID) {
	if r == nil || id == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	kept := r.hooks[:0]
	for _, hook := range r.hooks {
		if hook.ID != id {
			kept = append(kept, hook)
		}
	}
	r.hooks = kept
}

func (r *StartupHookRegistry) Snapshot() []StartupHookRegistration {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]StartupHookRegistration(nil), r.hooks...)
}

// RecordOperation identifies a record lifecycle operation.

type AuthOperation string

const (
	AuthPassword AuthOperation = "password"
	AuthOTP      AuthOperation = "otp"
	AuthTOTP     AuthOperation = "totp"
	AuthOAuth2   AuthOperation = "oauth2"
	AuthRefresh  AuthOperation = "refresh"
)

type AuthHookContext struct {
	Record     map[string]any
	Actor      *Actor
	Collection map[string]any
	Operation  AuthOperation
}
type AuthHook func(context.Context, *AuthHookContext) error

type AuthHookRegistration struct {
	ID       HookID
	Callback AuthHook
}
type AuthHookRegistry struct {
	mu     sync.RWMutex
	nextID uint64
	hooks  []AuthHookRegistration
}

func NewAuthHookRegistry() *AuthHookRegistry {
	return &AuthHookRegistry{}
}
func (r *AuthHookRegistry) Register(fn AuthHook) HookID {
	if r == nil || fn == nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	id := HookID(atomic.AddUint64(&r.nextID, 1))
	r.hooks = append(r.hooks, AuthHookRegistration{ID: id, Callback: fn})
	return id
}
func (r *AuthHookRegistry) Unregister(id HookID) {
	if r == nil || id == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	kept := r.hooks[:0]
	for _, hook := range r.hooks {
		if hook.ID != id {
			kept = append(kept, hook)
		}
	}
	r.hooks = kept
}
func (r *AuthHookRegistry) Snapshot() []AuthHookRegistration {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]AuthHookRegistration(nil), r.hooks...)
}

type HookID uint64

// HookRegistration is one callback in a registry snapshot.
//
// Snapshot returns detached slices, so callers may inspect the registration
// order without changing the registry being invoked.
type HookRegistration struct {
	ID       HookID
	Phase    HookPhase
	Callback RecordHook
}
type HookRegistry struct {
	mu     sync.RWMutex
	nextID uint64
	hooks  map[RecordOperation][]HookRegistration
}

func NewHookRegistry() *HookRegistry {
	return &HookRegistry{hooks: make(map[RecordOperation][]HookRegistration)}
}
func (r *HookRegistry) Register(op RecordOperation, phase HookPhase, fn RecordHook) HookID {
	if r == nil || fn == nil || (op != RecordCreate && op != RecordUpdate && op != RecordDelete) || (phase != HookPre && phase != HookPost) {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	id := HookID(atomic.AddUint64(&r.nextID, 1))
	cp := cloneHookMap(r.hooks)
	cp[op] = append(cp[op], HookRegistration{ID: id, Phase: phase, Callback: fn})
	r.hooks = cp
	return id
}
func (r *HookRegistry) Unregister(id HookID) {
	if r == nil || id == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := make(map[RecordOperation][]HookRegistration, len(r.hooks))
	for op, hs := range r.hooks {
		kept := make([]HookRegistration, 0, len(hs))
		for _, h := range hs {
			if h.ID != id {
				kept = append(kept, h)
			}
		}
		if len(kept) > 0 {
			cp[op] = kept
		}
	}
	r.hooks = cp
}
func (r *HookRegistry) Snapshot(op RecordOperation) []HookRegistration {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]HookRegistration(nil), r.hooks[op]...)
}
func cloneHookMap(in map[RecordOperation][]HookRegistration) map[RecordOperation][]HookRegistration {
	out := make(map[RecordOperation][]HookRegistration, len(in))
	for op, hs := range in {
		out[op] = append([]HookRegistration(nil), hs...)
	}
	return out
}
