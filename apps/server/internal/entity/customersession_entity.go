package entity

import "time"

// CustomerSession maps customer_sessions. TableID is nil for a reserve session (FR84).
type CustomerSession struct {
	ID        string     `gorm:"column:id;primaryKey"`
	TableID   *string    `gorm:"column:table_id"`
	TokenHash []byte     `gorm:"column:token_hash"`
	CreatedAt time.Time  `gorm:"column:created_at"`
	ExpiresAt time.Time  `gorm:"column:expires_at"`
	RevokedAt *time.Time `gorm:"column:revoked_at"`
}

func (CustomerSession) TableName() string { return "customer_sessions" }
