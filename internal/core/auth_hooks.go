package core

import (
	"context"
	"log"
	"time"
)

func (a *App) AuthHooks() *AuthHookRegistry {
	if a.authHooksMu == nil {
		return NewAuthHookRegistry()
	}
	a.authHooksMu.RLock()
	registry := a.authHooks
	a.authHooksMu.RUnlock()
	if registry == nil {
		registry = NewAuthHookRegistry()
		a.authHooksMu.Lock()
		if a.authHooks == nil {
			a.authHooks = registry
		}
		registry = a.authHooks
		a.authHooksMu.Unlock()
	}
	return registry
}

func (a *App) RegisterAuthHook(fn AuthHook) HookID {
	return a.AuthHooks().Register(fn)
}

func (a *App) UnregisterAuthHook(id HookID) {
	a.AuthHooks().Unregister(id)
}

func (a *App) runAuthHooks(ctx context.Context, op AuthOperation, col, rec map[string]any) {
	if hookGuarded(ctx) {
		return
	}
	for _, hook := range a.AuthHooks().Snapshot() {
		callCtx, cancel := context.WithTimeout(ctxWithHookGuard(ctx), 5*time.Second)
		event := &AuthHookContext{
			Record:     redactRecord(col, rec),
			Collection: redactCollection(col),
			Operation:  op,
			Actor:      &Actor{Record: redactRecord(col, rec), Collection: redactCollection(col)},
		}
		err := callAuthHook(callCtx, hook.Callback, event)
		cancel()
		if err != nil {
			log.Printf("auth %s hook failed: %v", op, err)
		}
	}
}

func callAuthHook(ctx context.Context, fn AuthHook, event *AuthHookContext) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = &authHookPanicError{value: recovered}
		}
	}()
	return fn(ctx, event)
}

type authHookPanicError struct{ value any }

func (e *authHookPanicError) Error() string { return "auth hook panic" }
