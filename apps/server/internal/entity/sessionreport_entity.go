package entity

import "time"

// SessionPaymentRow is one verified payment of a shift (select with coalesce, so no table mapping).
type SessionPaymentRow struct {
	ID                  string    `gorm:"column:id"`
	OrderID             string    `gorm:"column:order_id"`
	Method              string    `gorm:"column:method"`
	AmountRp            int64     `gorm:"column:amount_rp"`
	CashTenderedRp      int64     `gorm:"column:cash_tendered_rp"`
	CashChangeRp        int64     `gorm:"column:cash_change_rp"`
	ProviderReference   string    `gorm:"column:provider_reference"`
	ReceivingAccountKey string    `gorm:"column:receiving_account_key"`
	ReceivedAt          time.Time `gorm:"column:received_at"`
	VerifiedBy          string    `gorm:"column:verified_by"`
	VerifiedAt          time.Time `gorm:"column:verified_at"`
}

// SessionRefundRow is a refund joined with its (optional) disbursement.
type SessionRefundRow struct {
	ID         string     `gorm:"column:id"`
	OrderID    string     `gorm:"column:order_id"`
	AmountRp   int64      `gorm:"column:amount_rp"`
	Reason     string     `gorm:"column:reason"`
	Status     string     `gorm:"column:status"`
	CreatedBy  string     `gorm:"column:created_by"`
	DoneBy     string     `gorm:"column:done_by"`
	DoneAt     *time.Time `gorm:"column:done_at"`
	DoneMethod string     `gorm:"column:done_method"`
	DoneRef    string     `gorm:"column:done_ref"`
}
