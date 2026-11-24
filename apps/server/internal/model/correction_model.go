package model

import (
	"errors"
	"net/http"

	"github.com/thekujie/server/internal/entity"
)

// Business errors of corrections and the not-found payment path.
var (
	ErrNotMarkedNotFound    = errors.New("payment is not marked not found")
	ErrOrderNotPaid         = errors.New("order is not paid")
	ErrInvalidCorrection    = errors.New("invalid correction")
	ErrRefundExceedsPayment = errors.New("refunds would exceed the verified payment")
)

type CorrectionRequest struct {
	Reason    string `json:"reason"`
	Kind      string `json:"kind"`
	AmountRp  int64  `json:"amount_rp"`
	ItemLines string `json:"item_lines"`
}

type CancelNotFoundRequest struct {
	Reason string `json:"reason"`
}

// ProblemFromCorrection: a state the staff can fix by reloading is a conflict, a missing
// row a 404, the rest a 400 (as the previous API answered).
func ProblemFromCorrection(err error, title string) *Problem {
	switch {
	case errors.Is(err, ErrOrderNotFound):
		return NewProblem(http.StatusNotFound, "NOT_FOUND", "Tidak ditemukan", "Data tidak tersedia.")
	case errors.Is(err, ErrRefundExceedsPayment):
		return NewProblem(http.StatusConflict, "REFUND_EXCEEDS_PAYMENT", title, "Total pengembalian melebihi pembayaran terverifikasi.")
	case errors.Is(err, entity.ErrOrderNotAwaitingVerification), errors.Is(err, ErrNotMarkedNotFound), errors.Is(err, ErrOrderNotPaid):
		return NewProblem(http.StatusConflict, "STATE_CONFLICT", title, "Status saat ini tidak mengizinkan tindakan ini.")
	}
	return NewProblem(http.StatusBadRequest, "INVALID_INPUT", "Data tidak valid", "Permintaan tidak dapat diproses.")
}
