package com.thekujie.pos.application

import com.thekujie.pos.domain.CashKind
import com.thekujie.pos.domain.CashMove
import com.thekujie.pos.domain.CashPlace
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
) {
    val visible get() = CashRules.visible(moves, sessionId.takeIf { thisSession && it.isNotEmpty() }, kind, account, query)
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

    fun scope(thisSession: Boolean) = update { it.copy(thisSession = thisSession) }
    fun account(id: String) = update { it.copy(account = if (it.account == id) "" else id) }
    fun kind(value: CashKind) = update { it.copy(kind = value) }
    fun search(text: String) = update { it.copy(query = text) }
    fun detail(id: String?) = update { it.copy(detail = id) }
    fun clearMessage() = update { it.copy(message = "") }
    fun resetDialog() = update { it.copy(error = "") }

    /** [type] is "in", "out" or "transfer"; mockup `finreview` rules decide what is accepted. */
    fun submit(type: String, sourceId: String, targetId: String, amountRp: Long?, reason: String) {
        if (!state.open) return update { it.copy(error = "Buka sesi terlebih dahulu.") }
        val place = state.places.firstOrNull { it.id == sourceId }
        val error = when {
            amountRp == null || reason.isBlank() -> "Isi nominal dan keperluan."
            type == "transfer" && (targetId.isBlank() || targetId == sourceId) -> "Pilih tempat tujuan yang berbeda."
            type != "in" && place != null && amountRp > place.balanceRp -> "Nominal melebihi saldo tercatat. Periksa tempat uang."
            else -> ""
        }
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
}
