package model

import (
	"errors"
	"net/http"
	"time"

	"github.com/thekujie/server/internal/entity"
)

// Business errors of cash, recap and refund. Use cases return them unchanged so the
// action envelope and the future offline sync (T106) can classify them.
var (
	ErrInvalidCash         = errors.New("invalid cash operation")
	ErrInsufficientCash    = errors.New("insufficient cash balance")
	ErrAccountExists       = errors.New("cash account already exists")
	ErrCashAccountNotFound = errors.New("cash account not found")
	ErrNotLatePayment      = errors.New("order is not in a late-payment state")
	ErrInvalidPayment      = errors.New("invalid payment")
	ErrInvalidRefund       = errors.New("invalid refund completion")
)

// MaxRecapSpan bounds a recap range so one request cannot scan years of ledger.
const MaxRecapSpan = 366 * 24 * time.Hour

type RecapFilter struct {
	From, To  time.Time // [From, To)
	SessionID string    // set: only this shift's entries, From/To ignored
}

// AccountRecap is one money place over the period (FR59, FR76).
type AccountRecap struct {
	AccountID     string `json:"account_id"`
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	OpeningRp     int64  `json:"opening_rp"` // balance before From + opening floats inside the period
	InRp          int64  `json:"in_rp"`      // all incoming except opening floats
	OutRp         int64  `json:"out_rp"`
	ExpectedRp    int64  `json:"expected_rp"`   // opening + in - out
	CountedRp     *int64 `json:"counted_rp"`    // latest physical count in the period, nil if none
	DifferenceRp  int64  `json:"difference_rp"` // sum of count differences recorded in the period
	CountCount    int    `json:"count_count"`
	MovementCount int    `json:"movement_count"`
}

type CashRecap struct {
	From         time.Time      `json:"from"`
	To           time.Time      `json:"to"`
	SessionID    string         `json:"operational_session_id,omitempty"`
	Accounts     []AccountRecap `json:"accounts"`
	OpeningRp    int64          `json:"opening_rp"`
	InRp         int64          `json:"in_rp"`
	OutRp        int64          `json:"out_rp"`
	ExpectedRp   int64          `json:"expected_rp"`
	DifferenceRp int64          `json:"difference_rp"`
}

type CreateAccountRequest struct {
	AccountID string `json:"cash_account_id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	OpeningRp int64  `json:"opening_rp"`
}

type CashMovementRequest struct {
	MovementID string `json:"movement_id"`
	AccountID  string `json:"account_id"`
	Direction  string `json:"direction"`
	AmountRp   int64  `json:"amount_rp"`
	Reason     string `json:"reason"`
}

type CashTransferRequest struct {
	TransferID string `json:"transfer_id"`
	SourceID   string `json:"source_account_id"`
	DestID     string `json:"destination_account_id"`
	AmountRp   int64  `json:"amount_rp"`
	Reason     string `json:"reason"`
}

type CashCountRequest struct {
	CountID    string `json:"count_id"`
	AccountID  string `json:"account_id"`
	PhysicalRp int64  `json:"physical_amount_rp"`
	CountType  string `json:"count_type"`
	Reason     string `json:"difference_reason"`
}

type LatePaymentRequest struct {
	ProviderReference string    `json:"provider_reference"`
	AmountRp          int64     `json:"amount_rp"`
	ReceivedAt        time.Time `json:"received_at"`
}

type DoublePaymentRequest struct {
	ProviderReference string `json:"provider_reference"`
	AmountRp          int64  `json:"amount_rp"`
}

type CompleteRefundRequest struct {
	Method        string `json:"method"`
	Ref           string `json:"ref"`
	CashAccountID string `json:"cash_account_id"`
}

type AllocateRefundRequest struct {
	OrderID string `json:"order_id"`
}

type ClosingCheckResponse struct {
	SessionID string              `json:"session_id"`
	Status    string              `json:"status"`
	CanClose  bool                `json:"can_close"`
	Barriers  []*entity.OrderView `json:"barriers"`
}

// ProblemFromCash maps what the cash.create_account action may return; nil means "not mine".
func ProblemFromCash(err error) *Problem {
	switch {
	case errors.Is(err, ErrAccountExists):
		return NewProblem(http.StatusConflict, "ACCOUNT_EXISTS", "Tempat uang sudah ada", "Pakai ID lain.")
	case errors.Is(err, ErrInvalidCash):
		return NewProblem(http.StatusBadRequest, "INVALID_INPUT", "Data tidak valid", "Periksa isi aksi.")
	}
	return nil
}

// ProblemCashREST maps the cash endpoints: anything unlisted is "account not found", as before.
func ProblemCashREST(err error) *Problem {
	switch {
	case errors.Is(err, ErrInsufficientCash):
		return NewProblem(http.StatusConflict, "CASH_INSUFFICIENT", "Kas tidak cukup", "Saldo akun tidak mencukupi.")
	case errors.Is(err, ErrInvalidCash):
		return NewProblem(http.StatusBadRequest, "INVALID_INPUT", "Data tidak valid", "Periksa nominal, arah gerak kas, dan akun.")
	}
	return NewProblem(http.StatusNotFound, "NOT_FOUND", "Data tidak ditemukan", "Akun kas tidak tersedia.")
}

// ProblemFromRefund keeps one translation point from refund use-case errors to HTTP: a
// state the staff can fix by reloading is a conflict, a missing row a 404, the rest a 400.
func ProblemFromRefund(err error, title string) *Problem {
	switch {
	case errors.Is(err, ErrOrderNotFound):
		return NewProblem(http.StatusNotFound, "NOT_FOUND", "Tidak ditemukan", "Data tidak tersedia.")
	case errors.Is(err, ErrNotLatePayment), errors.Is(err, entity.ErrOrderNotAwaitingVerification),
		errors.Is(err, ErrPaymentReferenceUsed), errors.Is(err, ErrInvalidPayment),
		errors.Is(err, ErrCounterCheckoutExpired), errors.Is(err, ErrInvalidRefund):
		return NewProblem(http.StatusConflict, "STATE_CONFLICT", title, "Status saat ini tidak mengizinkan tindakan ini.")
	}
	// ErrInsufficientCash and unknown errors answer 400, as the previous API did.
	return NewProblem(http.StatusBadRequest, "INVALID_INPUT", "Data tidak valid", "Permintaan tidak dapat diproses.")
}
