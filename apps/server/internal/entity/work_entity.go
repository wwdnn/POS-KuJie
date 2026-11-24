package entity

import "time"

// FulfillmentRecord maps fulfillment_records (production and delivery events).
type FulfillmentRecord struct {
	ID                string    `gorm:"column:id;primaryKey"`
	WorkRequirementID string    `gorm:"column:work_requirement_id"`
	Kind              string    `gorm:"column:kind"`
	Quantity          int64     `gorm:"column:quantity"`
	ActorID           string    `gorm:"column:actor_id"`
	CreatedAt         time.Time `gorm:"column:created_at"`
}

func (FulfillmentRecord) TableName() string { return "fulfillment_records" }

// WorkDispatch maps work_dispatches (a ticket handed to a work group).
type WorkDispatch struct {
	ID           string    `gorm:"column:id;primaryKey"`
	OrderID      string    `gorm:"column:order_id"`
	WorkGroupID  string    `gorm:"column:work_group_id"`
	Method       string    `gorm:"column:method"`
	ActorID      string    `gorm:"column:actor_id"`
	DispatchedAt time.Time `gorm:"column:dispatched_at"`
}

func (WorkDispatch) TableName() string { return "work_dispatches" }

// EmergencyNote maps emergency_notes (paper order written down when the flow broke).
type EmergencyNote struct {
	ID                   string    `gorm:"column:id;primaryKey"`
	OriginalOrderCode    string    `gorm:"column:original_order_code"`
	MatchOrderID         *string   `gorm:"column:match_order_id"`
	Items                string    `gorm:"column:items"`
	CreatedBy            string    `gorm:"column:created_by"`
	OperationalSessionID *string   `gorm:"column:operational_session_id"`
	CreatedAt            time.Time `gorm:"column:created_at"`
}

func (EmergencyNote) TableName() string { return "emergency_notes" }
