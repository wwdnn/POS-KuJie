package entity

import "time"

// OperationalSession maps operational_sessions (one cafe shift).
type OperationalSession struct {
	ID               string     `gorm:"column:id;primaryKey"`
	Status           string     `gorm:"column:status"`
	CashAccountID    string     `gorm:"column:cash_account_id"`
	OpenedBy         *string    `gorm:"column:opened_by"`
	ClosedBy         *string    `gorm:"column:closed_by"`
	PhysicalAmountRp int64      `gorm:"column:physical_amount_rp"`
	DifferenceReason string     `gorm:"column:difference_reason"`
	OpenedAt         time.Time  `gorm:"column:opened_at"`
	ClosedAt         *time.Time `gorm:"column:closed_at"`
	Version          int64      `gorm:"column:version"`
}

func (OperationalSession) TableName() string { return "operational_sessions" }
