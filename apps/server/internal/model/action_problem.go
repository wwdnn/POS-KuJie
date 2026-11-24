package model

import "net/http"

// Problems of the action envelope and the catalog features; strings are the previous API's.

func ProblemIdempotencyReused() *Problem {
	return NewProblem(http.StatusConflict, "IDEMPOTENCY_KEY_REUSED", "Aksi sudah dipakai", "ID aksi telah digunakan untuk isi yang berbeda.")
}

func ProblemVersionConflict() *Problem {
	return NewProblem(http.StatusConflict, "VERSION_CONFLICT", "Data berubah", "Muat data terbaru lalu ulangi dengan ID aksi baru.")
}

// ProblemInvalidAction is the 400 of a malformed or unknown action payload.
func ProblemInvalidAction() *Problem { return ProblemInvalidInput("Periksa isi aksi.") }

func ProblemActionFormat() *Problem { return ProblemInvalidInput("Format aksi tidak valid.") }

func ProblemActionAdminOnly() *Problem { return ProblemForbidden("Aksi ini hanya untuk admin.") }

func ProblemInvalidCatalog() *Problem { return ProblemInvalidAction() }
