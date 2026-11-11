package com.thekujie.pos.domain

import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale

data class CashPlace(val id: String, val name: String, val balanceRp: Long, val kind: String = "")

/** One row of GET cash-recap `accounts`; [countedRp] is null when the place was never counted in the period. */
data class CashRecapAccount(
    val id: String, val name: String, val kind: String, val openingRp: Long, val inRp: Long, val outRp: Long,
    val expectedRp: Long, val countedRp: Long?, val differenceRp: Long,
)

data class CashRecap(
    val from: String, val to: String, val openingRp: Long, val inRp: Long, val outRp: Long, val expectedRp: Long, val differenceRp: Long,
    val accounts: List<CashRecapAccount>,
)

data class CashHour(val hour: Int, val incomingRp: Long, val outgoingRp: Long)

/** Mockup `financeSummary`: money in, money out, money moved between places, and the per-hour flow. */
data class CashSummary(val incomingRp: Long, val outgoingRp: Long, val transferRp: Long, val hours: List<CashHour>)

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

    /** Built-in places keep their mockup names; places an admin added use the name they were given. */
    fun placeName(id: String, places: List<CashPlace>) = if (id == "drawer" || id == "cafe") placeName(id) else places.firstOrNull { it.id == id }?.name ?: placeName(id)
    fun cardName(place: CashPlace) = if (place.id == "drawer" || place.id == "cafe") cardName(place.id) else place.name

    /** The "QRIS" card shows the first digital wallet; null means nothing to match against yet. */
    fun qrisPlace(places: List<CashPlace>) = places.firstOrNull { it.kind == "wallet" }
    fun extraPlaces(places: List<CashPlace>) = places.filter { it.id != "drawer" && it.id != "cafe" && it.id != qrisPlace(places)?.id }

    private fun isFlow(m: CashMove) = m.kind != "transfer" && m.kind != "opening"

    fun summary(moves: List<CashMove>): CashSummary {
        val byHour = moves.filter(::isFlow).groupBy { it.occurredAt.atZoneSameInstant(zone).hour }.toSortedMap()
        return CashSummary(
            moves.filter { isFlow(it) && it.incoming }.sumOf { it.amountRp },
            moves.filter { isFlow(it) && !it.incoming }.sumOf { it.amountRp },
            moves.filter { it.kind == "transfer" && it.incoming }.sumOf { it.amountRp },
            byHour.map { (h, list) -> CashHour(h, list.filter { it.incoming }.sumOf { it.amountRp }, list.filter { !it.incoming }.sumOf { it.amountRp }) },
        )
    }

    /**
     * Selisih of one recap row. The server stores a count's difference at count time, so money moved afterwards left
     * Seharusnya and Dihitung apart while Selisih stayed Rp0. Compare the latest count with the expected balance instead.
     */
    fun recapDifference(a: CashRecapAccount): Long = a.countedRp?.let { it - a.expectedRp } ?: a.differenceRp

    /** Recap totals for one place, or the whole recap when [placeId] is "all". Returns in, out. */
    fun recapTotals(recap: CashRecap, placeId: String): Pair<Long, Long> =
        if (placeId == "all") recap.inRp to recap.outRp else recap.accounts.filter { it.id == placeId }.let { a -> a.sumOf { it.inRp } to a.sumOf { it.outRp } }

    /** Digits only, zero allowed (an opening balance may be Rp0); null when the field is empty. */
    fun amountOrZero(text: String) = text.filter(Char::isDigit).toLongOrNull()

    fun kindOf(m: CashMove) = when { m.kind == "transfer" -> CashKind.TRANSFER; m.incoming -> CashKind.IN; else -> CashKind.OUT }
    fun chip(m: CashMove) = when (m.kind) { "refund_cash" -> "Refund"; "opening" -> "Saldo awal"; else -> kindOf(m).label }
    fun heading(m: CashMove) = when (m.kind) { "transfer" -> "Pindah uang"; "refund_cash" -> "Refund"; "opening" -> "Saldo awal"; else -> if (m.incoming) "Uang masuk" else "Uang keluar" }

    fun title(m: CashMove) = m.reason.ifBlank { when (m.kind) { "payment_cash" -> "Penjualan tunai"; "refund_cash" -> "Refund tunai"; "opening" -> "Saldo awal tempat uang"; else -> heading(m) } }
    fun role(role: String) = if (role.equals("admin", true)) "Admin" else "Kasir"
    fun time(m: CashMove) = m.occurredAt.atZoneSameInstant(zone).format(clock)
    fun date(m: CashMove) = m.occurredAt.atZoneSameInstant(zone).format(day)
    fun signed(m: CashMove, money: (Long) -> String) = (if (m.incoming) "+ " else "\u2212 ") + money(m.amountRp)

    /** Transfer destination that is always valid: keeps [current] when it is another place, else the logical counterpart (drawer<->cafe, then the first other place). */
    fun transferTarget(places: List<CashPlace>, source: String, current: String): String {
        val others = places.filter { it.id != source }
        return others.firstOrNull { it.id == current }?.id
            ?: others.firstOrNull { it.id == if (source == "drawer") "cafe" else "drawer" }?.id
            ?: others.firstOrNull()?.id.orEmpty()
    }

    /** Message for an unusable transfer destination, null when fine. Shown in the form, before the review step. */
    fun transferError(source: String, target: String) = when {
        target.isBlank() -> "Pilih tempat tujuan."
        target == source -> "Pilih tempat tujuan yang berbeda."
        else -> null
    }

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
