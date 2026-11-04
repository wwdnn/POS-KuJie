package store

import (
	"context"
	"errors"
	"testing"
)

func TestMemoryPing(t *testing.T) {
	memory := NewMemory()
	if err := memory.Ping(context.Background()); err != nil {
		t.Fatalf("Ping() = %v, want nil", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := memory.Ping(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Ping() = %v, want context.Canceled", err)
	}
}
