package core

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
)

func TestAuthHooksSuccessfulIssuanceAndFailedAuth(t *testing.T) {
	env := newEmailTestEnv(t, AuthPolicy{})
	rec := env.signup(t, "hook@example.com", "hook-pass-1")
	var mu sync.Mutex
	var events []*AuthHookContext
	env.app.RegisterAuthHook(func(_ context.Context, event *AuthHookContext) error {
		mu.Lock()
		defer mu.Unlock()
		events = append(events, event)
		return nil
	})
	if token, _, err := env.app.AuthWithPassword(context.Background(), env.col, "hook@example.com", "hook-pass-1"); err != nil || token == "" {
		t.Fatalf("successful auth token=%q err=%v", token, err)
	}
	if _, _, err := env.app.AuthWithPassword(context.Background(), env.col, "hook@example.com", "wrong"); !errors.Is(err, ErrAuth) {
		t.Fatalf("failed auth err=%v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(events) != 1 {
		t.Fatalf("events=%d, want one password event", len(events))
	}
	if events[0].Operation != AuthPassword {
		t.Fatalf("operation=%v, want password", events[0].Operation)
	}
	if strVal(events[0].Record, "password") != "" || strVal(events[0].Record, "tokenKey") != "" {
		t.Fatalf("hook record leaked secrets: %#v", events[0].Record)
	}
	if !reflect.DeepEqual(events[0].Record, events[0].Actor.Record) {
		t.Fatal("hook actor record differs from redacted record")
	}
	_ = rec
}

func TestAuthHooksMFACompletionExactlyOnce(t *testing.T) {
	env := newEmailTestEnv(t, AuthPolicy{})
	env.app.SetOTPGenerator(func(int) string { return "12345678" })
	enableOTPAndMFA(t, env, true, true, "")
	env.signup(t, "mfa-hooks@example.com", "mfa-hooks-pass-1")
	var mu sync.Mutex
	var ops []AuthOperation
	env.app.RegisterAuthHook(func(_ context.Context, event *AuthHookContext) error {
		mu.Lock()
		ops = append(ops, event.Operation)
		mu.Unlock()
		return nil
	})
	_, _, err := env.app.AuthWithPassword(context.Background(), env.col, "mfa-hooks@example.com", "mfa-hooks-pass-1")
	var required *MFARequiredError
	if !errors.As(err, &required) {
		t.Fatalf("password auth err=%v, want MFARequiredError", err)
	}
	if _, _, err := env.app.AuthWithOTP(context.Background(), env.col, required.MfaID, "12345678", "", ""); err != nil {
		t.Fatalf("MFA completion: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(ops, []AuthOperation{AuthOTP}) {
		t.Fatalf("hook operations=%v, want [otp]", ops)
	}
}

func TestAuthHooksOrderingUnregisterAndIsolation(t *testing.T) {
	env := newEmailTestEnv(t, AuthPolicy{})
	env.signup(t, "order-hooks@example.com", "order-hooks-pass-1")
	var got []int
	first := env.app.RegisterAuthHook(func(_ context.Context, _ *AuthHookContext) error {
		got = append(got, 1)
		return errors.New("expected hook error")
	})
	env.app.RegisterAuthHook(func(_ context.Context, _ *AuthHookContext) error {
		got = append(got, 2)
		panic("expected hook panic")
	})
	third := env.app.RegisterAuthHook(func(_ context.Context, _ *AuthHookContext) error {
		got = append(got, 3)
		return nil
	})
	env.app.UnregisterAuthHook(first)
	if token, _, err := env.app.AuthWithPassword(context.Background(), env.col, "order-hooks@example.com", "order-hooks-pass-1"); err != nil || token == "" {
		t.Fatalf("auth token=%q err=%v", token, err)
	}
	if !reflect.DeepEqual(got, []int{2, 3}) {
		t.Fatalf("hook order=%v, want [2 3]", got)
	}
	env.app.UnregisterAuthHook(third)
}
