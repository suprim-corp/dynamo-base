// Package mailer sends transactional account emails through SMTP or SES.
package mailer

import (
	"context"
	"errors"
	"sync"
)

// Message is a plain-text email sent to one or more recipients.
type Message struct {
	To       []string
	Subject  string
	TextBody string
}

// Mailer is the delivery contract used by the core auth flows.
type Mailer interface {
	Send(ctx context.Context, msg Message) error
}

// Memory is an in-memory Mailer for tests and local development.
type Memory struct {
	mu       sync.Mutex
	messages []Message
	failNext error
}

// NewMemory returns an empty in-memory mailer.
func NewMemory() *Memory {
	return &Memory{}
}

// Send records the message unless a one-shot failure was configured.
func (m *Memory) Send(ctx context.Context, msg Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(msg.To) == 0 {
		return errors.New("mailer: no recipients")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failNext != nil {
		err := m.failNext
		m.failNext = nil
		return err
	}
	cp := Message{
		To:       append([]string(nil), msg.To...),
		Subject:  msg.Subject,
		TextBody: msg.TextBody,
	}
	m.messages = append(m.messages, cp)
	return nil
}

// FailNext makes the next Send fail with err.
func (m *Memory) FailNext(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err == nil {
		err = errors.New("mailer: simulated failure")
	}
	m.failNext = err
}

// Messages returns a copy of all accepted messages.
func (m *Memory) Messages() []Message {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Message, len(m.messages))
	for i, msg := range m.messages {
		out[i] = Message{
			To:       append([]string(nil), msg.To...),
			Subject:  msg.Subject,
			TextBody: msg.TextBody,
		}
	}
	return out
}

// Reset clears recorded messages and any pending failure.
func (m *Memory) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.messages = nil
	m.failNext = nil
}
