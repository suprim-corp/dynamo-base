package store_test

import (
	"strings"
	"testing"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

func TestConfigFromEnvWaitTimeout(t *testing.T) {
	t.Setenv("DYNAMO_BASE_WAIT_TIMEOUT_SECONDS", "")
	cfg, err := store.ConfigFromEnv("")
	if err != nil || cfg.WaitTimeout != 0 || cfg.Table != "dynamo_base" {
		t.Fatalf("default config = %+v, %v", cfg, err)
	}
	t.Setenv("DYNAMO_BASE_WAIT_TIMEOUT_SECONDS", "45")
	cfg, err = store.ConfigFromEnv("custom")
	if err != nil || cfg.WaitTimeout != 45e9 || cfg.Table != "custom" {
		t.Fatalf("custom config = %+v, %v", cfg, err)
	}
	for _, raw := range []string{"0", "-5", "abc"} {
		t.Setenv("DYNAMO_BASE_WAIT_TIMEOUT_SECONDS", raw)
		if _, err := store.ConfigFromEnv(""); err == nil || !strings.Contains(err.Error(), "DYNAMO_BASE_WAIT_TIMEOUT_SECONDS") {
			t.Fatalf("invalid timeout %q err = %v, want env validation error", raw, err)
		}
	}
}
