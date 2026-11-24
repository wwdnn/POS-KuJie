package repository

import (
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/thekujie/server/internal/model"
	"gorm.io/gorm"
)

// ProcessedAction is one processed_actions row.
type ProcessedAction struct {
	RequestHash    string
	Response       json.RawMessage
	ChangePosition int64
}

// ActionRepository is the action ledger: processed_actions, change_log (positions
// come from publication_state) and the audit rows an action writes.
type ActionRepository struct{}

func NewActionRepository() *ActionRepository { return &ActionRepository{} }

// LockPublication serialises every ledger write, so change positions are gapless and ordered.
func (r *ActionRepository) LockPublication(tx *gorm.DB) error {
	return tx.Raw(`select position from publication_state where id=true for update`).Row().Scan(new(int64))
}

func (r *ActionRepository) Find(tx *gorm.DB, scopeType, scopeID, actionID string) (*ProcessedAction, error) {
	var a ProcessedAction
	err := tx.Raw(`select request_hash,response,change_position from processed_actions where scope_type=? and scope_id=? and action_id=?`,
		scopeType, scopeID, actionID).Row().Scan(&a.RequestHash, &a.Response, &a.ChangePosition)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &a, err
}

func (r *ActionRepository) Save(tx *gorm.DB, c model.ActionCommand, requestHash string, response json.RawMessage, position int64) error {
	return tx.Exec(`insert into processed_actions(scope_type,scope_id,action_id,request_hash,actor_id,outcome,response,change_position,created_at) values(?,?,?,?,?,'accepted',?,?,now())`,
		c.ScopeType, c.ScopeID, c.ActionID, requestHash, c.ActorID, string(response), position).Error
}

// SaveChange takes the next position and appends the change_log row.
func (r *ActionRepository) SaveChange(tx *gorm.DB, entityType, entityID, operation string, payload json.RawMessage) (int64, error) {
	var position int64
	if err := tx.Raw(`update publication_state set position=position+1 where id=true returning position`).Row().Scan(&position); err != nil {
		return 0, err
	}
	return position, tx.Exec(`insert into change_log(position,entity_type,entity_id,operation,payload) values(?,?,?,?,?)`,
		position, entityType, entityID, operation, string(payload)).Error
}

func (r *ActionRepository) SaveAudit(tx *gorm.DB, actorID, actorRole, action, entityType, entityID string, metadata json.RawMessage) error {
	if len(metadata) == 0 {
		metadata = json.RawMessage(`{}`)
	}
	return tx.Exec(`insert into audit_log(actor_id,actor_role,action,entity_type,entity_id,metadata) values(?,?,?,?,?,?)`,
		actorID, actorRole, action, entityType, entityID, string(metadata)).Error
}
