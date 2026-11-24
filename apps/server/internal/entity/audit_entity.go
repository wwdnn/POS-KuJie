package entity

import "time"

// AuditLog maps audit_log. Metadata is a jsonb document; never put secrets in it.
type AuditLog struct {
	ID         int64     `gorm:"column:id;primaryKey;autoIncrement"`
	ActorID    string    `gorm:"column:actor_id"`
	ActorRole  string    `gorm:"column:actor_role"`
	Action     string    `gorm:"column:action"`
	EntityType string    `gorm:"column:entity_type"`
	EntityID   string    `gorm:"column:entity_id"`
	Reason     string    `gorm:"column:reason"`
	Metadata   string    `gorm:"column:metadata"`
	OccurredAt time.Time `gorm:"column:occurred_at;autoCreateTime"`
}

func (AuditLog) TableName() string { return "audit_log" }
