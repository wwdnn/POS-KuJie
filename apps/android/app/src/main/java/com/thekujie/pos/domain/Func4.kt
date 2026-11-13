package com.thekujie.pos.domain

/** Online-only action attempted without a connection to the server. */
class OfflineException(message: String) : Exception(message)

/** One page of paid-but-unreleased reserve orders (`GET /staff/reserves`, keyset cursor). */
data class ReservePage(val orders: List<QrisOrder>, val next: String?)

/** FR96: offline action the server archived instead of applying. [reason] is the server code, e.g. CLOCK_AHEAD. */
data class QuarantineItem(
    val actionId: String, val type: String, val reason: String, val receivedAt: String,
    val status: String, val note: String, val summary: String,
) {
    val reasonLabel: String get() = QuarantineRules.reasonLabel(reason)
    val typeLabel: String get() = QuarantineRules.typeLabel(type)
}

object QuarantineRules {
    /** Local rows still marked quarantined that the server no longer lists as open: an admin approved or rejected them. */
    fun settled(local: List<String>, serverOpen: List<String>): List<String> = local.filter { it !in serverOpen }

    fun reasonLabel(code: String) = when (code) {
        "CLOCK_AHEAD" -> "Jam perangkat lebih cepat dari server"
        "" -> "Perlu diperiksa"
        else -> "Perlu diperiksa ($code)"
    }

    fun typeLabel(type: String) = when (type) {
        "emergency.match_note" -> "Catatan darurat"
        "order.record_cash_sale" -> "Penjualan tunai"
        "cash.record_movement" -> "Catatan kas"
        else -> type
    }

    /** Cashier-facing line for a push outcome that needs a person (null: nothing to show). */
    fun outcomeReason(outcome: String, code: String): String? = when {
        outcome == "quarantined" -> "Dikarantina: ${reasonLabel(code).replaceFirstChar { it.lowercase() }}. Menunggu admin."
        outcome == "conflict" && code == "PAPER_NUMBER_USED" -> "Nomor kertas sudah dipakai. Periksa catatan."
        else -> null
    }
}
