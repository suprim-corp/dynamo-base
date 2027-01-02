package core_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/core"
)

func TestStartupHooksRunInOrderOnceAndRedactConfig(t *testing.T) {
	app := core.New(nil)
	app.SetStartupConfig(map[string]any{
		"DYNAMO_BASE_APP_NAME":      "demo",
		"DYNAMO_BASE_SMTP_PASSWORD": "secret",
		"nested":                    map[string]any{"clientSecret": "also-secret", "visible": "ok"},
	})
	var mu sync.Mutex
	var order []int
	var seen map[string]any
	for _, n := range []int{1, 2, 3} {
		n := n
		app.RegisterStartupHook(func(_ context.Context, event *core.StartupHookContext) error {
			mu.Lock()
			defer mu.Unlock()
			order = append(order, n)
			if n == 1 {
				seen = event.Config
				event.Config["DYNAMO_BASE_APP_NAME"] = "mutated"
			}
			return nil
		})
	}
	if err := app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	gotOrder := make([]string, len(order))
	for i, n := range order {
		gotOrder[i] = strconv.Itoa(n)
	}
	if got := strings.Join(gotOrder, ""); got != "123" {
		t.Fatalf("startup order = %v", order)
	}
	if seen["DYNAMO_BASE_SMTP_PASSWORD"] != "[REDACTED]" {
		t.Fatalf("password leaked in config: %#v", seen)
	}
	nested := seen["nested"].(map[string]any)
	if nested["clientSecret"] != "[REDACTED]" || nested["visible"] != "ok" {
		t.Fatalf("nested secret redaction = %#v", nested)
	}
}

func TestStartupHookErrorPanicAndTimeoutAbort(t *testing.T) {
	t.Run("error aborts", func(t *testing.T) {
		app := core.New(nil)
		called := 0
		app.RegisterStartupHook(func(context.Context, *core.StartupHookContext) error { called++; return errors.New("stop") })
		app.RegisterStartupHook(func(context.Context, *core.StartupHookContext) error { called++; return nil })
		err := app.Start(context.Background())
		if err == nil || !strings.Contains(err.Error(), "stop") || called != 1 {
			t.Fatalf("err=%v called=%d", err, called)
		}
	})
	t.Run("panic aborts", func(t *testing.T) {
		app := core.New(nil)
		err := func() error {
			app.RegisterStartupHook(func(context.Context, *core.StartupHookContext) error { panic("boom") })
			return app.Start(context.Background())
		}()
		if err == nil || !strings.Contains(err.Error(), "startup hook panic") {
			t.Fatalf("panic err=%v", err)
		}
	})
	t.Run("timeout is observable", func(t *testing.T) {
		app := core.New(nil)
		app.RegisterStartupHook(func(ctx context.Context, _ *core.StartupHookContext) error {
			<-ctx.Done()
			return ctx.Err()
		})
		started := time.Now()
		err := app.Start(context.Background())
		if err == nil || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("timeout err=%v", err)
		}
		if elapsed := time.Since(started); elapsed < 4*time.Second || elapsed > 7*time.Second {
			t.Fatalf("timeout elapsed=%s", elapsed)
		}
	})
}
