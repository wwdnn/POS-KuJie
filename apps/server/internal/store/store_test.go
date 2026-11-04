package store

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/thekujie/server/internal/domain"
	"sync"
	"testing"
	"time"
)

func TestOpeningAtomicAndIdempotent(t *testing.T) {
	s := NewMemory()
	u := domain.StaffUser{ID: "cashier", Role: domain.Cashier}
	ctx := context.Background()
	makeAction := func(id, session string) Action {
		b, _ := json.Marshal(map[string]any{"session_id": session, "physical_amount_rp": 1000})
		return Action{ID: id, Type: "session.open", Payload: b, OccurredAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	}
	actions := []Action{makeAction("a", "one"), makeAction("b", "two")}
	results := make([]error, 2)
	var wg sync.WaitGroup
	for i := range actions {
		wg.Add(1)
		go func(i int) { defer wg.Done(); _, results[i] = s.ApplyAction(ctx, u, actions[i]) }(i)
	}
	wg.Wait()
	success, conflict := 0, 0
	for _, err := range results {
		if err == nil {
			success++
		} else if errors.Is(err, ErrConflict) {
			conflict++
		} else {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("success=%d conflict=%d", success, conflict)
	}
	winner := actions[0]
	if results[0] != nil {
		winner = actions[1]
	}
	if _, err := s.ApplyAction(ctx, u, winner); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if _, err := s.ApplyAction(ctx, u, makeAction(winner.ID, "changed")); !errors.Is(err, ErrIdempotency) {
		t.Fatalf("reused ID: %v", err)
	}
}
