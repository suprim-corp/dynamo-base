package migrate

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

type leaseHeartbeat struct {
	cancel context.CancelFunc
	done   chan struct{}
	once   sync.Once
	mu     sync.Mutex
	err    error
}

func newLeaseHeartbeat(parent context.Context, st store.Store, owner string, lease time.Duration) *leaseHeartbeat {
	ctx, cancel := context.WithCancel(parent)
	h := &leaseHeartbeat{cancel: cancel, done: make(chan struct{})}
	interval := lease / 3
	if interval <= 0 {
		interval = time.Second
	}
	go func() {
		defer close(h.done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := st.RenewMigrationLock(ctx, owner, lease); err != nil {
					h.mu.Lock()
					h.err = fmt.Errorf("migration lock lease lost: %w", err)
					h.mu.Unlock()
					h.cancel()
					return
				}
			}
		}
	}()
	return h
}

func (h *leaseHeartbeat) check(ctx context.Context) error {
	h.mu.Lock()
	err := h.err
	h.mu.Unlock()
	if err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
		return nil
	}
}

func (h *leaseHeartbeat) stop() {
	h.once.Do(func() { h.cancel() })
	<-h.done
}
