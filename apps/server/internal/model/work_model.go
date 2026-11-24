package model

import (
	"errors"
	"net/http"
)

// Business errors of the work actions. Usecases return them unchanged so the action
// envelope and the offline sync (T106) can classify them.
var (
	ErrFulfillmentConflict = errors.New("fulfillment conflict")
	ErrNotQueued           = errors.New("order is not queued")
	ErrInvalidDispatch     = errors.New("invalid dispatch")
	ErrInvalidNote         = errors.New("invalid emergency note")
	ErrPaperNumberUsed     = errors.New("paper number already used")
)

// ProblemFromWork maps what a staff work action may return; nil means "not mine".
// The previous API only reached these through offline sync (outcome conflict /
// PAPER_NUMBER_USED / rejected); the live envelope answers the same classes as HTTP.
func ProblemFromWork(err error) *Problem {
	switch {
	case errors.Is(err, ErrFulfillmentConflict), errors.Is(err, ErrNotQueued):
		return ProblemVersionConflict()
	case errors.Is(err, ErrPaperNumberUsed):
		return NewProblem(http.StatusConflict, "PAPER_NUMBER_USED", "Nomor kertas sudah dipakai", "Nomor kertas ini sudah tercatat di shift ini.")
	case errors.Is(err, ErrInvalidDispatch), errors.Is(err, ErrInvalidNote):
		return ProblemInvalidAction()
	}
	return nil
}
