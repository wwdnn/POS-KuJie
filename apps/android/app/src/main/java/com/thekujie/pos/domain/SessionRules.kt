package com.thekujie.pos.domain

enum class StaffRole { KASIR, ADMIN, LAINNYA }
enum class SessionStatus { BELUM_DIBUKA, AKTIF, BERHENTI_MENERIMA, CLOSING_TERTUNDA, DITUTUP }

data class LoginCredentials(val username: String, val password: String)
data class OpeningSummary(val openingCash: Long, val previousClosingCash: Long?, val difference: Long?, val reason: String?)

object LoginValidator {
    fun error(credentials: LoginCredentials): String? = when {
        credentials.username.isBlank() -> "Nama pengguna wajib diisi."
        credentials.password.isBlank() -> "Kata sandi wajib diisi."
        else -> null
    }
}

data class OpeningPreview(val cashRp: Long?, val differenceRp: Long?) {
    val needsReason get() = differenceRp != null && differenceRp != 0L
}

object SessionRules {
    fun preview(cashText: String, previousClosingCash: Long?): OpeningPreview {
        val cash = cashText.toLongOrNull()
        return OpeningPreview(cash, if (cash != null && previousClosingCash != null) cash - previousClosingCash else null)
    }

    fun canUseCounter(role: StaffRole): Boolean = role == StaffRole.KASIR || role == StaffRole.ADMIN

    fun label(status: SessionStatus): String = when (status) {
        SessionStatus.BELUM_DIBUKA -> "POS belum dibuka"
        SessionStatus.AKTIF -> "Aktif menerima pesanan"
        SessionStatus.BERHENTI_MENERIMA -> "Berhenti menerima pesanan"
        SessionStatus.CLOSING_TERTUNDA -> "Closing tertunda"
        SessionStatus.DITUTUP -> "Sudah ditutup"
    }

    fun transition(current: SessionStatus, next: SessionStatus): SessionStatus {
        val allowed = when (current) {
            SessionStatus.BELUM_DIBUKA -> setOf(SessionStatus.AKTIF)
            SessionStatus.AKTIF -> setOf(SessionStatus.BERHENTI_MENERIMA, SessionStatus.CLOSING_TERTUNDA)
            SessionStatus.BERHENTI_MENERIMA -> setOf(SessionStatus.AKTIF, SessionStatus.CLOSING_TERTUNDA)
            SessionStatus.CLOSING_TERTUNDA -> setOf(SessionStatus.DITUTUP)
            SessionStatus.DITUTUP -> setOf(SessionStatus.BELUM_DIBUKA)
        }
        require(next in allowed) { "Perubahan status sesi tidak valid." }
        return next
    }

    fun canOpen(status: SessionStatus, role: StaffRole): Boolean =
        status == SessionStatus.BELUM_DIBUKA && role in setOf(StaffRole.KASIR, StaffRole.ADMIN)

    fun opening(openingCash: Long, previousClosingCash: Long?, reason: String?): OpeningSummary {
        require(openingCash >= 0) { "Kas awal tidak boleh negatif." }
        val difference = previousClosingCash?.let { openingCash - it }
        require(difference == null || difference == 0L || !reason.isNullOrBlank()) {
            "Alasan selisih wajib diisi."
        }
        return OpeningSummary(openingCash, previousClosingCash, difference, reason?.trim())
    }
}
