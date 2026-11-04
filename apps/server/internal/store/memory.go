package store

import "context"

// Memory is an in-process store for local development.
type Memory struct{}

func NewMemory() *Memory {
	return &Memory{}
}

func (m *Memory) Ping(ctx context.Context) error {
	return ctx.Err()
}

func (m *Memory) Close() error {
	return nil
}

var _ Store = (*Memory)(nil)
