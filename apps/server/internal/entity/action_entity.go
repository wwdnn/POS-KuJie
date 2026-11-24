package entity

import "time"

// ProcessedAction maps processed_actions: the idempotency record of one action.
type ProcessedAction struct {
	ScopeType      string    `gorm:"column:scope_type;primaryKey"`
	ScopeID        string    `gorm:"column:scope_id;primaryKey"`
	ActionID       string    `gorm:"column:action_id;primaryKey"`
	RequestHash    string    `gorm:"column:request_hash"`
	ActorID        string    `gorm:"column:actor_id"`
	Outcome        string    `gorm:"column:outcome"`
	Response       string    `gorm:"column:response"`
	ChangePosition int64     `gorm:"column:change_position"`
	CreatedAt      time.Time `gorm:"column:created_at"`
}

func (ProcessedAction) TableName() string { return "processed_actions" }

// ChangeLog maps change_log; position comes from publication_state.
type ChangeLog struct {
	Position   int64  `gorm:"column:position;primaryKey;autoIncrement:false"`
	EntityType string `gorm:"column:entity_type"`
	EntityID   string `gorm:"column:entity_id"`
	Operation  string `gorm:"column:operation"`
	Payload    string `gorm:"column:payload"`
}

func (ChangeLog) TableName() string { return "change_log" }
