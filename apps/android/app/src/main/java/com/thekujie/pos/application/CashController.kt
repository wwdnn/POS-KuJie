package com.thekujie.pos.application

import com.thekujie.pos.domain.CashKind
import com.thekujie.pos.domain.CashMove
import com.thekujie.pos.domain.CashPlace
import com.thekujie.pos.domain.CashRecap
import com.thekujie.pos.domain.CashRules
import com.thekujie.pos.domain.SessionStatus

data class CashState(
    val places: List<CashPlace> = emptyList(),
    val moves: List<CashMove> = emptyList(),
    val sessionId: String = "",
    val open: Boolean = false,
    val loaded: Boolean = false,
    val thisSession: Boolean = true,
    val account: String = "",
    val kind: CashKind = CashKind.ALL,
    val query: String = "",
    val detail: String? = null,
    /** Set while a submit is in flight so a double tap cannot send twice. */
    val busy: Boolean = false,
    /** Dialog-facing result: non-empty error keeps the dialog open, [done] closes it. */
    val error: String = "",
    val done: Int = 0,
    val message: String = "",
    /** Rows drawn so far; the ledger grows by [PAGE] per "Muat lagi" so a long day never builds hundreds of views. */
    val shown: Int = CashController.PAGE,
    val recap: CashRecap? = null,
    val recapBusy: Boolean = false,
    val recapError: String = "",
) {
    val visible get() = CashRules.visible(moves, sessionId.takeIf { thisSession && it.isNotEmpty() }, kind, account, query)
    val summary get() = CashRules.summary(visible)
}

/** Kas page: ledger of money in/out/moved, manual notes through the outbox, transfers and spot counts online only. */
class CashController(
    private val book: CashBookRepository,
    private val session: SessionRepository,
    private val sync: SyncRepository,
    runner: (() -> Unit) -> Unit = { it() },
) : Controller<CashState>(CashState(), runner) {

    fun load() = background {
        runCatching { sync.push() }
        runCatching {
            Triple(book.places(), book.moves(), runCatching { session.current() }.getOrNull())
        }.onSuccess { (places, moves, current) ->
            val open = current?.status == SessionStatus.AKTIF || current?.status == SessionStatus.BERHENTI_MENERIMA
            update { it.copy(places = places, moves = moves, sessionId = current?.id.orEmpty(), open = open, loaded = true) }
        }
            .onFailure { e -> update { it.copy(loaded = true, message = message(e, "Gagal memuat kas.")) } }
    }

    fun scope(thisSession: Boolean) = update { it.copy(thisSession = thisSession, shown = PAGE) }
    fun account(id: String) = update { it.copy(account = if (it.account == id) "" else id, shown = PAGE) }
    fun kind(value: CashKind) = update { it.copy(kind = value, shown = PAGE) }
    fun search(text: String) = update { it.copy(query = text, shown = PAGE) }
    fun more() = update { it.copy(shown = it.shown + PAGE) }
    fun detail(id: String?) = update { it.copy(detail = id) }
    fun clearMessage() = update { it.copy(message = "") }
    fun resetDialog() = update { it.copy(error = "") }

    fun showError(text: String) = update { it.copy(error = text) }

    /** Form rules shared by the entry form (checked before the review step) and [submit]; empty means fine. */
    fun check(type: String, sourceId: String, targetId: String, amountRp: Long?, reason: String): String {
        val place = state.places.firstOrNull { it.id == sourceId }
        return when {
            type == "transfer" && CashRules.transferError(sourceId, targetId) != null -> CashRules.transferError(sourceId, targetId)!!
            amountRp == null || reason.isBlank() -> "Isi nominal dan keperluan."
            type != "in" && place != null && place.kind == "wallet" && place.balanceRp == 0L -> "Cocokkan saldo tempat uang ini terlebih dahulu."
            type != "in" && place != null && amountRp > place.balanceRp -> "Nominal melebihi saldo tercatat. Periksa tempat uang."
            else -> ""
        }
    }

    /** [type] is "in", "out" or "transfer"; mockup `finreview` rules decide what is accepted. */
    fun submit(type: String, sourceId: String, targetId: String, amountRp: Long?, reason: String) {
        if (!state.open) return update { it.copy(error = "Buka sesi terlebih dahulu.") }
        val error = check(type, sourceId, targetId, amountRp, reason)
        if (error.isNotEmpty()) return update { it.copy(error = error) }
        if (!claim({ it.busy }, { it.copy(busy = true, error = "") })) return
        val amount = amountRp!!
        val note = reason.trim()
        background {
            val result = runCatching {
                if (type == "transfer") { book.transfer(sourceId, targetId, amount, note); "" }
                else if (book.record(sourceId, type, amount, note)) "" else "Tersimpan di perangkat, dikirim saat tersambung."
            }
            result.onSuccess { info -> update { it.copy(busy = false, done = it.done + 1, message = info.ifEmpty { "Catatan disimpan." }) }; load() }
                .onFailure { e -> update { it.copy(busy = false, error = message(e, if (type == "transfer") "Pindah uang memerlukan koneksi." else "Gagal menyimpan.")) } }
        }
    }

    fun count(accountId: String, physicalRp: Long?, note: String) {
        if (physicalRp == null || note.isBlank()) return update { it.copy(error = "Isi saldo dan catatan pemeriksaan.") }
        if (!claim({ it.busy }, { it.copy(busy = true, error = "") })) return
        background {
            runCatching { book.count(accountId, physicalRp, note.trim()) }
                .onSuccess { update { it.copy(busy = false, done = it.done + 1, message = "Hasil hitung disimpan.") }; load() }
                .onFailure { e -> update { it.copy(busy = false, error = message(e, "Hitung fisik memerlukan koneksi.")) } }
        }
    }

    /**
     * Rekap periode. Cashier: no dates, own open shift. Admin: WIB days, [to] inclusive, `from <= to` (ISO strings sort like dates).
     * A newer request replaces an older one still in flight.
     */
    fun loadRecap(admin: Boolean, from: String, to: String) {
        if (admin && (from.isBlank() || to.isBlank())) return update { it.copy(recapError = "Pilih tanggal mulai dan akhir.") }
        if (admin && from > to) return update { it.copy(recapError = "Tanggal akhir harus sama atau setelah tanggal mulai.") }
        update { it.copy(recapBusy = true, recapError = "") }
        background {
            runCatching { book.recap(from.takeIf { admin }, to.takeIf { admin }) }
                .onSuccess { r -> update { it.copy(recap = r, recapBusy = false) } }
                .onFailure { e -> update { it.copy(recapBusy = false, recapError = recapMessage(e)) } }
        }
    }
    /** A route-less 404 (plain "404 page not found", no problem code) means the server build predates cash-recap. */
    private fun recapMessage(e: Throwable): String =
        if ((e as? com.thekujie.pos.data.ApiFailure)?.result.let { it is com.thekujie.pos.data.ApiResult.HttpError && it.status == 404 && it.code.isEmpty() }) "Server belum mendukung rekap. Perbarui server lalu coba lagi."
        else message(e, "Rekap memerlukan koneksi.")
    fun clearRecap() = update { it.copy(recap = null, recapError = "", recapBusy = false) }

    /** Admin adds a place: [kind] bank, wallet or cafe; the opening balance (Rp0 allowed) is not income. */
    fun createPlace(name: String, kind: String, openingText: String) {
        val opening = CashRules.amountOrZero(openingText)
        val error = when {
            name.isBlank() || opening == null -> "Isi nama dan saldo awal (boleh 0)."
            state.places.any { it.name.equals(name.trim(), true) } -> "Tempat uang sudah ada."
            else -> ""
        }
        if (error.isNotEmpty()) return update { it.copy(error = error) }
        if (!claim({ it.busy }, { it.copy(busy = true, error = "") })) return
        val id = "place-" + java.util.UUID.randomUUID().toString().take(8)
        background {
            runCatching { book.createPlace(id, name.trim(), kind, opening!!) }
                .onSuccess { update { it.copy(busy = false, done = it.done + 1, message = "Tempat uang ditambahkan · saldo awal bukan pemasukan.") }; load() }
                .onFailure { e -> update { it.copy(busy = false, error = message(e, "Gagal menambah tempat uang.")) } }
        }
    }

    companion object { const val PAGE = 10 }
}
