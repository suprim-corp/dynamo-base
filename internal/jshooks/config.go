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

// ConfigFromEnv reads the JS hook settings. Empty values use defaults.
func ConfigFromEnv() Config {
	dir := os.Getenv("DYNAMO_BASE_JS_HOOKS_DIR")
	if dir == "" {
		dir = os.Getenv("DYNAMO_BASE_HOOKS_DIR")
	}
	timeout := DefaultTimeout
	if raw := os.Getenv("DYNAMO_BASE_JS_HOOKS_TIMEOUT"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			timeout = time.Duration(n) * time.Millisecond
		}
	}
	stack := DefaultMaxStack
	if raw := os.Getenv("DYNAMO_BASE_JS_HOOKS_MAX_STACK"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			stack = n
		}
	}
	return (Config{Dir: dir, Timeout: timeout, MaxStack: stack}).Normalize()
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
