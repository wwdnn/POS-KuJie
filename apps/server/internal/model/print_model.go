package model

import (
	"errors"
	"net/http"
)

// Business errors of print records and the sync quarantine. Usecases return them unchanged
// so the action envelope and the offline sync (T106) can classify them.
var (
	ErrInvalidPrint     = errors.New("invalid print record")
	ErrPrintJobNotFound = errors.New("print job not found")
	// ErrPrintFinal: the job already ended in success or manual. Printing again is a
	// reprint (a new job), never one more attempt on the same job.
	ErrPrintFinal = errors.New("print job already finished")
	// ErrDuplicatePrint is a resent record whose content matches the stored one.
	ErrDuplicatePrint = errors.New("print record already stored")
	// ErrPrintIDConflict is an id reused for different content.
	ErrPrintIDConflict    = errors.New("print id reused with different content")
	ErrQuarantineNotFound = errors.New("quarantined action not found")
	ErrQuarantineResolved = errors.New("quarantined action already resolved")
)

// ProblemFromPrint maps what the print actions may return; nil means "not mine".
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

// ProblemFromQuarantine maps sync.resolve_quarantine; nil means "not mine".
func ProblemFromQuarantine(err error) *Problem {
	switch {
	case errors.Is(err, ErrQuarantineNotFound):
		return NewProblem(http.StatusNotFound, "NOT_FOUND", "Aksi tidak ditemukan", "Aksi karantina tidak ada.")
	case errors.Is(err, ErrQuarantineResolved):
		return NewProblem(http.StatusConflict, "ALREADY_RESOLVED", "Sudah diputuskan", "Aksi karantina sudah diputuskan.")
	}
	return nil
}
