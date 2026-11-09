package com.thekujie.pos.domain

import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale

data class CashPlace(val id: String, val name: String, val balanceRp: Long)

data class CashMove(
    val id: String, val accountId: String, val sessionId: String, val direction: String, val amountRp: Long,
    val kind: String, val reason: String, val actor: String, val role: String, val occurredAt: OffsetDateTime,
) {
    val incoming get() = direction == "in"
}

enum class CashKind(val label: String) { ALL("Semua"), IN("Masuk"), OUT("Keluar"), TRANSFER("Pindah") }

/** Mockup `financeRows`/`financeEvents` rules over server ledger rows. */
object CashRules {
    private val zone: ZoneId = ZoneId.of("Asia/Jakarta")
    private val clock = DateTimeFormatter.ofPattern("HH.mm", Locale.US)
    private val day = DateTimeFormatter.ofPattern("d MMM yyyy", Locale.forLanguageTag("id-ID"))

    /** Mockup place names: cards say "Kas kafe"/"Kas kasir", pickers say "Laci kasir". */
    fun cardName(id: String) = if (id == "drawer") "Kas kasir" else "Kas kafe"
    fun placeName(id: String) = if (id == "drawer") "Laci kasir" else "Kas kafe"

    fun kindOf(m: CashMove) = when { m.kind == "transfer" -> CashKind.TRANSFER; m.incoming -> CashKind.IN; else -> CashKind.OUT }
    fun chip(m: CashMove) = if (m.kind == "refund_cash") "Refund" else kindOf(m).label
    fun heading(m: CashMove) = when (m.kind) { "transfer" -> "Pindah uang"; "refund_cash" -> "Refund"; else -> if (m.incoming) "Uang masuk" else "Uang keluar" }

    fun title(m: CashMove) = m.reason.ifBlank { when (m.kind) { "payment_cash" -> "Penjualan tunai"; "refund_cash" -> "Refund tunai"; else -> heading(m) } }
    fun role(role: String) = if (role.equals("admin", true)) "Admin" else "Kasir"
    fun time(m: CashMove) = m.occurredAt.atZoneSameInstant(zone).format(clock)
    fun date(m: CashMove) = m.occurredAt.atZoneSameInstant(zone).format(day)
    fun signed(m: CashMove, money: (Long) -> String) = (if (m.incoming) "+ " else "\u2212 ") + money(m.amountRp)

    /** Money text to rupiah, null when empty or zero (a movement needs a positive amount). */
    fun amount(text: String) = text.filter(Char::isDigit).toLongOrNull()?.takeIf { it > 0 }

    fun visible(moves: List<CashMove>, sessionId: String?, kind: CashKind, accountId: String, query: String): List<CashMove> {
        val q = query.trim().lowercase()
        return moves.filter { m ->
            (sessionId == null || m.sessionId == sessionId) && (kind == CashKind.ALL || kindOf(m) == kind) &&
                (accountId.isEmpty() || m.accountId == accountId) &&
                (q.isEmpty() || listOf(title(m), placeName(m.accountId), m.actor, role(m.role)).any { it.lowercase().contains(q) })
        }.sortedByDescending { it.occurredAt }
    }
}
