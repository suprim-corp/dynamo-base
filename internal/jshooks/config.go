package jshooks

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultTimeout  = time.Second
	MinTimeout      = time.Millisecond
	MaxTimeout      = 30 * time.Second
	DefaultMaxStack = 1024
)

// Config controls loading and execution of embedded JavaScript hooks.
type Config struct {
	Dir      string
	Timeout  time.Duration
	MaxStack int
}

// ConfigFromEnv reads the JS hook settings using the canonical DYNAMO_BASE_JS_HOOKS_* names.
// Empty values use defaults. Invalid values return an error instead of being silently clamped.
func ConfigFromEnv() (Config, error) {
	cfg := Config{Dir: strings.TrimSpace(os.Getenv("DYNAMO_BASE_JS_HOOKS_DIR")), Timeout: DefaultTimeout, MaxStack: DefaultMaxStack}
	if raw := strings.TrimSpace(os.Getenv("DYNAMO_BASE_JS_HOOKS_TIMEOUT")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < int(MinTimeout/time.Millisecond) || n > int(MaxTimeout/time.Millisecond) {
			return Config{}, fmt.Errorf("invalid DYNAMO_BASE_JS_HOOKS_TIMEOUT %q: must be between %d and %d milliseconds", raw, MinTimeout/time.Millisecond, MaxTimeout/time.Millisecond)
		}
		cfg.Timeout = time.Duration(n) * time.Millisecond
	}
	if raw := strings.TrimSpace(os.Getenv("DYNAMO_BASE_JS_HOOKS_MAX_STACK")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			return Config{}, fmt.Errorf("invalid DYNAMO_BASE_JS_HOOKS_MAX_STACK %q: must be a positive integer", raw)
		}
		cfg.MaxStack = n
	}
	return cfg, nil
}

// Normalize applies safe bounds and canonicalizes the script directory.
func (c Config) Normalize() Config {
	c.Dir = strings.TrimSpace(c.Dir)
	if c.Timeout == 0 {
		c.Timeout = DefaultTimeout
	}
	if c.Timeout < MinTimeout {
		c.Timeout = MinTimeout
	}
	if c.Timeout > MaxTimeout {
		c.Timeout = MaxTimeout
	}
	if c.MaxStack <= 0 {
		c.MaxStack = DefaultMaxStack
	}
	return c
}

func (c Config) validate() error {
	if c.Timeout < MinTimeout || c.Timeout > MaxTimeout {
		return fmt.Errorf("javascript hook timeout must be between %s and %s", MinTimeout, MaxTimeout)
	}
	if c.MaxStack <= 0 {
		return fmt.Errorf("javascript hook max stack must be positive")
	}
	return nil
}
