package entity

import "time"

type SessionStatus string

const (
	NotOpen          SessionStatus = "not_open"
	ActiveAccepting  SessionStatus = "active_accepting"
	StoppedAccepting SessionStatus = "stopped_accepting"
	PendingClose     SessionStatus = "pending_close"
	Closed           SessionStatus = "closed"
)

type Role string

const (
	Admin   Role = "admin"
	Cashier Role = "cashier"
)

type OperationalSessionView struct {
	ID               string        `json:"session_id"`
	Status           SessionStatus `json:"status"`
	CashAccountID    string        `json:"cash_account_id"`
	PhysicalAmountRp int64         `json:"physical_amount_rp"`
	DifferenceReason string        `json:"difference_reason,omitempty"`
	OpenedAt         time.Time     `json:"opened_at"`
	Version          int64         `json:"version"`
}
type StaffUserView struct {
	ID           string `json:"user_id"`
	Username     string `json:"username"`
	Name         string `json:"name"`
	Role         Role   `json:"role"`
	PasswordHash string `json:"-"`
	Active       bool   `json:"active"`
}
type MenuCategory struct {
	ID           string `json:"category_id"`
	Name         string `json:"name"`
	DisplayOrder int    `json:"display_order"`
	Active       bool   `json:"active"`
	Version      int64  `json:"version"`
}
type WorkGroup struct {
	ID      string `json:"group_id"`
	Name    string `json:"name"`
	Active  bool   `json:"active"`
	Version int64  `json:"version"`
}
type MenuItemView struct {
	ID             string   `json:"menu_id"`
	CategoryID     string   `json:"category_id"`
	WorkGroupID    string   `json:"work_group_id"`
	Name           string   `json:"name"`
	Description    string   `json:"description"`
	DisplayOrder   int      `json:"display_order"`
	PriceRp        int64    `json:"price_rp"`
	Active         bool     `json:"active"`
	Available      bool     `json:"available"`
	OptionGroupIDs []string `json:"option_group_ids"`
	MediaID        string   `json:"media_id"`
	ImageURL       string   `json:"image_url"`
	ThumbURL       string   `json:"thumb_url"`
	Version        int64    `json:"version"`
}

// MediaObject describes the stored photo. Width, height and bytes are those of
// the card variant; Mime is the format the admin uploaded.
type MediaObjectView struct {
	ID     string `json:"media_id"`
	Mime   string `json:"mime"`
	Bytes  int    `json:"bytes"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}
type OptionGroup struct {
	ID       string   `json:"group_id"`
	Name     string   `json:"name"`
	Min      int      `json:"min"`
	Max      int      `json:"max"`
	Required bool     `json:"required"`
	Active   bool     `json:"active"`
	Options  []Option `json:"options"`
	Version  int64    `json:"version"`
}
type Option struct {
	ID      string `json:"option_id"`
	Name    string `json:"name"`
	PriceRp int64  `json:"price_rp"`
	Active  bool   `json:"active"`
}
type Table struct {
	ID      string `json:"table_id"`
	Name    string `json:"name"`
	Code    string `json:"code"`
	Active  bool   `json:"active"`
	Version int64  `json:"version"`
}
type CashAccount struct {
	ID        string `json:"cash_account_id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	BalanceRp int64  `json:"balance_rp"`
	Version   int64  `json:"version"`
}
