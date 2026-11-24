package entity

import "time"

// StaffUser maps staff_users. PasswordHash is bcrypt; it never leaves usecase.
type StaffUser struct {
	ID           string    `gorm:"column:id;primaryKey"`
	Username     string    `gorm:"column:username"`
	Name         string    `gorm:"column:name"`
	Role         string    `gorm:"column:role"`
	PasswordHash string    `gorm:"column:password_hash"`
	Active       bool      `gorm:"column:active"`
	CreatedAt    time.Time `gorm:"column:created_at;autoCreateTime"`
	UpdatedAt    time.Time `gorm:"column:updated_at;autoUpdateTime"`
}

func (StaffUser) TableName() string { return "staff_users" }

// StaffSession maps staff_sessions. TokenHash is the sha256 of the bearer token.
type StaffSession struct {
	ID         string     `gorm:"column:id;primaryKey"`
	UserID     string     `gorm:"column:user_id"`
	TokenHash  []byte     `gorm:"column:token_hash"`
	DeviceID   *string    `gorm:"column:device_id"`
	CreatedAt  time.Time  `gorm:"column:created_at"`
	LastSeenAt time.Time  `gorm:"column:last_seen_at"`
	ExpiresAt  time.Time  `gorm:"column:expires_at"`
	RevokedAt  *time.Time `gorm:"column:revoked_at"`
	User       StaffUser  `gorm:"foreignKey:UserID;references:ID"`
}

func (StaffSession) TableName() string { return "staff_sessions" }

// LoginAttempt maps login_attempts: one counter row per username.
type LoginAttempt struct {
	Username    string     `gorm:"column:username;primaryKey"`
	Failures    int        `gorm:"column:failures;default:0"`
	LockedUntil *time.Time `gorm:"column:locked_until"`
	UpdatedAt   time.Time  `gorm:"column:updated_at;autoUpdateTime"`
}

func (LoginAttempt) TableName() string { return "login_attempts" }
