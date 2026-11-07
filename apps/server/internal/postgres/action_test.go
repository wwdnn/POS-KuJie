package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/thekujie/server/internal/application"
)

func TestActionRepositoryPersistsResultAndReturnsDuplicateAfterRetry(t *testing.T) {
	runner, pool := openTransactionTest(t)
	cleanupActions(t, pool)
	service := application.NewActionService(runner, NewActionRepository(runner))
	command := application.ActionCommand{ScopeType: "device", ScopeID: "tablet-1", ActionID: "action-1", Type: "cash.record_movement", ActorID: "staff-1", ActorRole: "cashier", Request: json.RawMessage(`{"amount":1000}`), EntityType: "cash_movement", EntityID: "movement-1"}
	var calls atomic.Int64
	apply := func(ctx context.Context) (json.RawMessage, error) {
		calls.Add(1)
		if _, err := runner.Exec(ctx, `insert into outbox_jobs(id,kind,payload) values('action-effect','test','{}')`); err != nil {
			return nil, err
		}
		return json.RawMessage(`{"movement_id":"movement-1"}`), nil
	}
	first, err := service.Execute(context.Background(), command, apply)
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Execute(context.Background(), command, apply)
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 || first.ChangePosition != 1 || second.Outcome != "duplicate" || second.ChangePosition != first.ChangePosition {
		t.Fatalf("calls=%d first=%+v second=%+v", calls.Load(), first, second)
	}
	var actions, changes, audits, effects int
	if err := pool.QueryRow(context.Background(), `select (select count(*) from processed_actions),(select count(*) from change_log),(select count(*) from audit_log),(select count(*) from outbox_jobs where id='action-effect')`).Scan(&actions, &changes, &audits, &effects); err != nil {
		t.Fatal(err)
	}
	if actions != 1 || changes != 1 || audits != 1 || effects != 1 {
		t.Fatalf("actions=%d changes=%d audits=%d effects=%d", actions, changes, audits, effects)
	}
}

func TestActionRepositoryRejectsPayloadMismatchAndRollsBackApplyError(t *testing.T) {
	runner, pool := openTransactionTest(t)
	cleanupActions(t, pool)
	service := application.NewActionService(runner, NewActionRepository(runner))
	command := application.ActionCommand{ScopeType: "device", ScopeID: "tablet-1", ActionID: "action-1", Type: "test", ActorID: "staff-1", ActorRole: "cashier", Request: json.RawMessage(`{"value":1}`), EntityType: "test", EntityID: "entity-1"}
	if _, err := service.Execute(context.Background(), command, func(context.Context) (json.RawMessage, error) { return json.RawMessage(`{}`), nil }); err != nil {
		t.Fatal(err)
	}
	command.Request = json.RawMessage(`{"value":2}`)
	if _, err := service.Execute(context.Background(), command, func(context.Context) (json.RawMessage, error) { t.Fatal("must not apply"); return nil, nil }); !errors.Is(err, application.ErrActionIDReused) {
		t.Fatalf("err=%v", err)
	}
	command.ActionID = "action-2"
	want := errors.New("apply failed")
	if _, err := service.Execute(context.Background(), command, func(ctx context.Context) (json.RawMessage, error) {
		_, e := runner.Exec(ctx, `insert into outbox_jobs(id,kind,payload) values('rolled-back','test','{}')`)
		if e != nil {
			return nil, e
		}
		return nil, want
	}); !errors.Is(err, want) {
		t.Fatalf("err=%v", err)
	}
	var count int
	if err := pool.QueryRow(context.Background(), `select count(*) from outbox_jobs where id='rolled-back'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("count=%d", count)
	}
}

func TestActionRepositorySerializesConcurrentSameAction(t *testing.T) {
	runner, pool := openTransactionTest(t)
	cleanupActions(t, pool)
	service := application.NewActionService(runner, NewActionRepository(runner))
	command := application.ActionCommand{ScopeType: "device", ScopeID: "tablet-1", ActionID: "action-race", Type: "test", ActorID: "staff-1", ActorRole: "cashier", Request: json.RawMessage(`{"value":1}`), EntityType: "test", EntityID: "entity-1"}
	var calls atomic.Int64
	errorsCh := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := service.Execute(context.Background(), command, func(context.Context) (json.RawMessage, error) { calls.Add(1); return json.RawMessage(`{}`), nil })
			errorsCh <- err
		}()
	}
	for range 2 {
		if err := <-errorsCh; err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("calls=%d", calls.Load())
	}
}

func cleanupActions(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `truncate processed_actions, change_log, audit_log, outbox_jobs; update publication_state set position=0`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), `truncate processed_actions, change_log, audit_log, outbox_jobs; update publication_state set position=0`); err != nil {
			t.Error(err)
		}
	})
}
