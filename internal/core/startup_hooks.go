package core

import (
	"context"
	"fmt"
	"strings"
	"time"
)

const startupHookTimeout = 5 * time.Second

// SetStartupConfig sets the configuration snapshot passed to startup hooks.
// Values are cloned and sensitive keys are replaced when App.Start runs.
func (a *App) SetStartupConfig(config map[string]any) {
	if a == nil || a.startupHooksMu == nil {
		return
	}
	a.startupHooksMu.Lock()
	defer a.startupHooksMu.Unlock()
	if config == nil {
		a.startupConfig = nil
		return
	}
	a.startupConfig = deepCloneMap(config)
}

// StartupConfig returns a detached copy of the configured startup snapshot.
func (a *App) StartupConfig() map[string]any {
	if a == nil || a.startupHooksMu == nil {
		return nil
	}
	a.startupHooksMu.RLock()
	defer a.startupHooksMu.RUnlock()
	return deepCloneMap(a.startupConfig)
}

// RegisterStartupHook registers a callback that runs once during App.Start.
func (a *App) RegisterStartupHook(fn StartupHook) HookID {
	if a == nil || a.startupHooksMu == nil {
		return 0
	}
	a.startupHooksMu.RLock()
	registry := a.startupHooks
	a.startupHooksMu.RUnlock()
	if registry == nil {
		return 0
	}
	return registry.Register(fn)
}

// UnregisterStartupHook removes a startup callback before App.Start runs.
func (a *App) UnregisterStartupHook(id HookID) {
	if a == nil || a.startupHooksMu == nil {
		return
	}
	a.startupHooksMu.RLock()
	registry := a.startupHooks
	a.startupHooksMu.RUnlock()
	if registry != nil {
		registry.Unregister(id)
	}
}

// StartupHooks returns the current startup registry.
func (a *App) StartupHooks() *StartupHookRegistry {
	if a == nil || a.startupHooksMu == nil {
		return NewStartupHookRegistry()
	}
	a.startupHooksMu.Lock()
	defer a.startupHooksMu.Unlock()
	if a.startupHooks == nil {
		a.startupHooks = NewStartupHookRegistry()
	}
	return a.startupHooks
}

// Start runs startup hooks in registration order. It is safe to call more than
// once; only the first call executes callbacks and its result is returned to
// every caller.
func (a *App) Start(ctx context.Context) error {
	if a == nil {
		return fmt.Errorf("nil app")
	}
	a.startupOnce.Do(func() {
		a.startupErr = a.runStartupHooks(ctx)
	})
	return a.startupErr
}

func (a *App) runStartupHooks(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	registry := a.StartupHooks()
	configValue := redactStartupValue(a.StartupConfig())
	config, _ := configValue.(map[string]any)
	for _, hook := range registry.Snapshot() {
		callCtx, cancel := context.WithTimeout(ctx, startupHookTimeout)
		event := &StartupHookContext{Config: deepCloneMap(config)}
		err := callStartupHook(callCtx, hook.Callback, event)
		cancel()
		if err != nil {
			return err
		}
	}
	return nil
}

func callStartupHook(ctx context.Context, fn StartupHook, event *StartupHookContext) error {
	result := make(chan error, 1)
	go func() {
		var err error
		defer func() {
			if recovered := recover(); recovered != nil {
				err = fmt.Errorf("startup hook panic: %v", recovered)
			}
			result <- err
		}()
		err = fn(ctx, event)
	}()
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func redactStartupValue(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			if startupSecretKey(key) {
				out[key] = "[REDACTED]"
			} else {
				out[key] = redactStartupValue(item)
			}
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = redactStartupValue(item)
		}
		return out
	default:
		return value
	}
}

func startupSecretKey(key string) bool {
	key = strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(key, "-", "_"), ".", "_"))
	for _, part := range []string{"secret", "password", "passwd", "token", "tokenkey", "pepper", "credential", "private"} {
		if strings.Contains(key, part) {
			return true
		}
	}
	return strings.Contains(key, "_key") || strings.HasSuffix(key, "_auth")
}
