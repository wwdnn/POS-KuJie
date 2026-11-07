package application

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

type fakeActionTransactions struct{}

func (fakeActionTransactions) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

type fakeActionRepository struct {
	actions map[string]ProcessedAction
	changes []Change
	audits  []AuditEvent
}

func (f *fakeActionRepository) LockPublication(context.Context) error { return nil }
func (f *fakeActionRepository) FindAction(_ context.Context, scopeType, scopeID, actionID string) (*ProcessedAction, error) {
	action, ok := f.actions[scopeType+"/"+scopeID+"/"+actionID]
	if !ok {
		return nil, nil
	}
	return &action, nil
}
func (f *fakeActionRepository) SaveAction(_ context.Context, action ProcessedAction) error {
	f.actions[action.ScopeType+"/"+action.ScopeID+"/"+action.ID] = action
	return nil
}
func (f *fakeActionRepository) SaveChange(_ context.Context, change Change) (int64, error) {
	change.Position = int64(len(f.changes) + 1)
	f.changes = append(f.changes, change)
	return change.Position, nil
}
func (f *fakeActionRepository) SaveAudit(_ context.Context, event AuditEvent) error {
	f.audits = append(f.audits, event)
	return nil
}

func TestActionExecuteReturnsStoredResultForCanonicalDuplicate(t *testing.T) {
	repository := &fakeActionRepository{actions: map[string]ProcessedAction{}}
	service := NewActionService(fakeActionTransactions{}, repository)
	calls := 0
	command := ActionCommand{ScopeType: "device", ScopeID: "tablet-1", ActionID: "action-1", Type: "cash.record_movement", ActorID: "staff-1", ActorRole: "cashier", Request: json.RawMessage(`{"amount":1000,"account":"drawer"}`), EntityType: "cash_movement", EntityID: "movement-1"}
	apply := func(context.Context) (json.RawMessage, error) {
		calls++
		return json.RawMessage(`{"movement_id":"movement-1"}`), nil
	}
	first, err := service.Execute(context.Background(), command, apply)
	if err != nil {
		t.Fatal(err)
	}
	command.Request = json.RawMessage(`{ "account":"drawer", "amount":1000 }`)
	second, err := service.Execute(context.Background(), command, apply)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || first.Outcome != "accepted" || second.Outcome != "duplicate" || string(second.Response) != `{"movement_id":"movement-1"}` || len(repository.changes) != 1 || len(repository.audits) != 1 {
		t.Fatalf("calls=%d first=%+v second=%+v changes=%d audits=%d", calls, first, second, len(repository.changes), len(repository.audits))
	}
}

func TestActionExecuteRejectsReusedIDWithDifferentPayload(t *testing.T) {
	repository := &fakeActionRepository{actions: map[string]ProcessedAction{}}
	service := NewActionService(fakeActionTransactions{}, repository)
	command := ActionCommand{ScopeType: "device", ScopeID: "tablet-1", ActionID: "action-1", Type: "cash.record_movement", ActorID: "staff-1", ActorRole: "cashier", Request: json.RawMessage(`{"amount":1000}`), EntityType: "cash_movement", EntityID: "movement-1"}
	if _, err := service.Execute(context.Background(), command, func(context.Context) (json.RawMessage, error) { return json.RawMessage(`{}`), nil }); err != nil {
		t.Fatal(err)
	}
	command.Request = json.RawMessage(`{"amount":2000}`)
	_, err := service.Execute(context.Background(), command, func(context.Context) (json.RawMessage, error) {
		t.Fatal("must not apply reused action")
		return nil, nil
	})
	if !errors.Is(err, ErrActionIDReused) {
		t.Fatalf("err=%v", err)
	}
}
