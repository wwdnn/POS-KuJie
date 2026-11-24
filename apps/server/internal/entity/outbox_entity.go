package entity

import "time"

// OutboxJob maps outbox_jobs. Zero-valued columns carry a default tag so an Enqueue
// (Create) leaves status, attempts and available_at to the table defaults.
type OutboxJob struct {
	ID          string     `gorm:"column:id;primaryKey"`
	Kind        string     `gorm:"column:kind"`
	Payload     []byte     `gorm:"column:payload;type:jsonb"`
	Status      string     `gorm:"column:status;default:pending"`
	Attempts    int        `gorm:"column:attempts;default:0"`
	AvailableAt time.Time  `gorm:"column:available_at;default:now()"`
	LockedAt    *time.Time `gorm:"column:locked_at"`
	LockedBy    *string    `gorm:"column:locked_by"`
	LastError   string     `gorm:"column:last_error;default:''"`
	CreatedAt   time.Time  `gorm:"column:created_at;default:now()"`
	CompletedAt *time.Time `gorm:"column:completed_at"`
}

func (OutboxJob) TableName() string { return "outbox_jobs" }
