package model

import (
	"errors"
	"net/http"
)

var (
	ErrSessionAlreadyOpen = errors.New("an operational session is already open")
	ErrReserveUndecided   = errors.New("untaken reserve needs a closing decision")
	ErrNoOpenSession      = errors.New("no operational session is open")
	ErrInvalidSession     = errors.New("invalid operational session command")
	ErrClosingBlocked     = errors.New("orders are still unsettled")
	ErrFinalCountRequired = errors.New("closing needs a physical count of this session's drawer")
	ErrNotReserve         = errors.New("order is not a reserve")
	ErrNotAwaitingKitchen = errors.New("reserve order is not waiting for kitchen confirmation")
)

// ProblemFromSession maps session/reserve errors on POST /staff/actions exactly as the old API did.
// Closing barriers are not listed: through the envelope they stayed 500 (REST close answers them).
func ProblemFromSession(err error) *Problem {
	switch {
	case errors.Is(err, ErrSessionAlreadyOpen), errors.Is(err, ErrInvalidSession):
		return ProblemVersionConflict()
	case errors.Is(err, ErrNoOpenSession):
		return NewProblem(http.StatusConflict, "ORDERING_CLOSED", "Pemesanan ditutup", "Tidak ada shift yang menerima pesanan.")
	case errors.Is(err, ErrNotAwaitingKitchen):
		return NewProblem(http.StatusConflict, "NOT_AWAITING_KITCHEN", "Bukan reserve menunggu dapur", "Pesanan bukan reserve yang menunggu konfirmasi dapur.")
	case errors.Is(err, ErrNotReserve):
		return NewProblem(http.StatusConflict, "NOT_RESERVE", "Bukan reserve lunas", "Pesanan bukan reserve yang sudah lunas dan menunggu dilepas.")
	}
	return nil
}
