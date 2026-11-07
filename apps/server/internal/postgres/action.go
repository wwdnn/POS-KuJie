package postgres

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
	"github.com/thekujie/server/internal/application"
)

type ActionRepository struct {
	transactions *TransactionRunner
}

func NewActionRepository(transactions *TransactionRunner) *ActionRepository {
	return &ActionRepository{transactions: transactions}
}

func (r *ActionRepository) LockPublication(ctx context.Context) error {
	return r.transactions.QueryRow(ctx, `select position from publication_state where id=true for update`).Scan(new(int64))
}

func (r *ActionRepository) FindAction(ctx context.Context, scopeType, scopeID, actionID string) (*application.ProcessedAction, error) {
	var action application.ProcessedAction
	err := r.transactions.QueryRow(ctx, `select scope_type,scope_id,action_id,request_hash,actor_id,outcome,response,change_position,created_at from processed_actions where scope_type=$1 and scope_id=$2 and action_id=$3`, scopeType, scopeID, actionID).Scan(&action.ScopeType, &action.ScopeID, &action.ID, &action.RequestHash, &action.ActorID, &action.Outcome, &action.Response, &action.ChangePosition, &action.CreatedAt)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return &action, err
}

func (r *ActionRepository) SaveAction(ctx context.Context, action application.ProcessedAction) error {
	_, err := r.transactions.Exec(ctx, `insert into processed_actions(scope_type,scope_id,action_id,request_hash,actor_id,outcome,response,change_position,created_at) values($1,$2,$3,$4,$5,$6,$7,$8,$9)`, action.ScopeType, action.ScopeID, action.ID, action.RequestHash, action.ActorID, action.Outcome, action.Response, action.ChangePosition, action.CreatedAt)
	return err
}

func (r *ActionRepository) SaveChange(ctx context.Context, change application.Change) (int64, error) {
	var position int64
	if err := r.transactions.QueryRow(ctx, `update publication_state set position=position+1 where id=true returning position`).Scan(&position); err != nil {
		return 0, err
	}
	_, err := r.transactions.Exec(ctx, `insert into change_log(position,entity_type,entity_id,operation,payload) values($1,$2,$3,$4,$5)`, position, change.EntityType, change.EntityID, change.Operation, change.Payload)
	return position, err
}

func (r *ActionRepository) SaveAudit(ctx context.Context, event application.AuditEvent) error {
	metadata := event.Metadata
	if len(metadata) == 0 {
		metadata = json.RawMessage(`{}`)
	}
	_, err := r.transactions.Exec(ctx, `insert into audit_log(actor_id,actor_role,action,entity_type,entity_id,metadata) values($1,$2,$3,$4,$5,$6)`, event.ActorID, event.ActorRole, event.Action, event.EntityType, event.EntityID, metadata)
	return err
}

var _ application.ActionRepository = (*ActionRepository)(nil)
