package model

import (
	"errors"
	"net/http"
)

var (
	ErrInvalidPrint       = errors.New("invalid print record")
	ErrPrintJobNotFound   = errors.New("print job not found")
	ErrPrintFinal         = errors.New("print job already finished")
	ErrDuplicatePrint     = errors.New("print record already stored")
	ErrPrintIDConflict    = errors.New("print id reused with different content")
	ErrQuarantineNotFound = errors.New("quarantined action not found")
	ErrQuarantineResolved = errors.New("quarantined action already resolved")
)

func ProblemFromPrint(err error) *Problem {
	switch {
	case errors.Is(err, ErrPrintFinal):
		return ProblemVersionConflict()
	case errors.Is(err, ErrPrintIDConflict), errors.Is(err, ErrDuplicatePrint):
		return ProblemIdempotencyReused()
	case errors.Is(err, ErrInvalidPrint), errors.Is(err, ErrPrintJobNotFound):
		return ProblemInvalidAction()
	}
	return nil
}

func ProblemFromQuarantine(err error) *Problem {
	switch {
	case errors.Is(err, ErrQuarantineNotFound):
		return NewProblem(http.StatusNotFound, "NOT_FOUND", "Aksi tidak ditemukan", "Aksi karantina tidak ada.")
	case errors.Is(err, ErrQuarantineResolved):
		return NewProblem(http.StatusConflict, "ALREADY_RESOLVED", "Sudah diputuskan", "Aksi karantina sudah diputuskan.")
	}
	return nil
}
