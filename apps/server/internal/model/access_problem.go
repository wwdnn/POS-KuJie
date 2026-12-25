package model

import "net/http"

// Codes, titles and details are the exact strings the previous API answered with.

func ProblemUnauthorized(detail string) *Problem {
	return NewProblem(http.StatusUnauthorized, "UNAUTHORIZED", "Akses ditolak", detail)
}

func ProblemForbidden(detail string) *Problem {
	return NewProblem(http.StatusForbidden, "FORBIDDEN", "Akses ditolak", detail)
}

func ProblemInvalidInput(detail string) *Problem {
	return NewProblem(http.StatusBadRequest, "INVALID_INPUT", "Data tidak valid", detail)
}

func ProblemInternal(title, detail string) *Problem {
	return NewProblem(http.StatusInternalServerError, "INTERNAL_ERROR", title, detail)
}

func ProblemInvalidCredentials() *Problem {
	return NewProblem(http.StatusUnauthorized, "INVALID_CREDENTIALS", "Login gagal", "Username atau kata sandi salah.")
}

func ProblemRateLimited() *Problem {
	return NewProblem(http.StatusTooManyRequests, "RATE_LIMITED", "Terlalu banyak percobaan", "Coba lagi beberapa saat lagi.")
}

func ProblemOrderRateLimited() *Problem {
	return NewProblem(http.StatusTooManyRequests, "ORDER_RATE_LIMITED", "Pemesanan diblokir sementara", "Kamu terlalu sering memesan sehingga diblokir sementara dan belum boleh memesan lagi. Tunggu sebentar atau hubungi kasir.")
}

func ProblemInvalidUser() *Problem {
	return ProblemInvalidInput("Periksa username, nama, peran, dan kata sandi (8 sampai 72 karakter).")
}

func ProblemUserNotFound() *Problem {
	return NewProblem(http.StatusNotFound, "NOT_FOUND", "Pengguna tidak ditemukan", "Pengguna tidak tersedia.")
}

func ProblemUsernameTaken() *Problem {
	return NewProblem(http.StatusConflict, "USERNAME_TAKEN", "Username dipakai", "Pilih username lain.")
}

func ProblemSelfLockout() *Problem {
	return NewProblem(http.StatusConflict, "SELF_LOCKOUT", "Tidak diizinkan", "Admin tidak dapat menonaktifkan atau menurunkan dirinya sendiri.")
}

func ProblemLastAdmin() *Problem {
	return NewProblem(http.StatusConflict, "LAST_ADMIN", "Tidak diizinkan", "Minimal satu admin aktif harus tersisa.")
}

func ProblemTableNotFound() *Problem {
	return NewProblem(http.StatusNotFound, "TABLE_NOT_FOUND", "Meja tidak ditemukan", "Meja tidak tersedia.")
}

func ProblemForbidden2(title, detail string) *Problem {
	return NewProblem(http.StatusForbidden, "FORBIDDEN", title, detail)
}
