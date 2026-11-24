package entity

// OutboxJob maps outbox_jobs. T106 only enqueues (export); the worker side is T107.
type OutboxJob struct {
	ID      string `gorm:"column:id;primaryKey"`
	Kind    string `gorm:"column:kind"`
	Payload []byte `gorm:"column:payload;type:jsonb"`
}

func (OutboxJob) TableName() string { return "outbox_jobs" }
