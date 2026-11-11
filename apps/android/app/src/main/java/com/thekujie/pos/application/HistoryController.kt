package com.thekujie.pos.application

import com.thekujie.pos.domain.QrisOrder
import com.thekujie.pos.domain.QrisRefund
import com.thekujie.pos.domain.Transaction

/** Detail dialog data: the order lines and refunds load after the row opens. */
data class HistoryDetail(val row: Transaction, val order: QrisOrder? = null, val refunds: List<QrisRefund> = emptyList(), val loaded: Boolean = false)

data class HistoryState(
    val rows: List<Transaction> = emptyList(),
    val nextCursor: String? = null,
    val query: String = "",
    val refundOnly: Boolean = false,
    /** Orders still owed money back, whatever the filter or search says. */
    val pending: Int = 0,
    val loaded: Boolean = false,
    val loadingMore: Boolean = false,
    val detail: HistoryDetail? = null,
    val busy: Boolean = false,
    val error: String = "",
    val done: Int = 0,
    /** Bumps when a problem note is saved so the panel closes only that dialog. */
    val issueDone: Int = 0,
    val message: String = "",
)

/** Riwayat: paid orders newest first, server-side search and refund filter, keyset paging, refund settle from the detail. */
class HistoryController(private val history: HistoryRepository, runner: (() -> Unit) -> Unit = { it() }) :
    Controller<HistoryState>(HistoryState(), runner) {

    fun load() = background {
        val (query, refundOnly) = state.query to state.refundOnly
        runCatching { history.page(query, refundOnly, null) }.onSuccess { page ->
            // A newer search or filter already replaced this one: drop the stale answer.
            if (state.query == query && state.refundOnly == refundOnly) update { it.copy(rows = page.items, nextCursor = page.nextCursor, loaded = true) }
        }.onFailure { e -> update { it.copy(loaded = true, message = message(e, "Gagal memuat riwayat.")) } }
        runCatching { history.page("", true, null).items.size }.onSuccess { n -> update { it.copy(pending = n) } }
    }

    fun more() {
        val cursor = state.nextCursor ?: return
        if (!claim({ it.loadingMore }, { it.copy(loadingMore = true) })) return
        val (query, refundOnly) = state.query to state.refundOnly
        background {
            runCatching { history.page(query, refundOnly, cursor) }.onSuccess { page ->
                update { if (it.query == query && it.refundOnly == refundOnly) it.copy(rows = it.rows + page.items, nextCursor = page.nextCursor, loadingMore = false) else it.copy(loadingMore = false) }
            }.onFailure { e -> update { it.copy(loadingMore = false, message = message(e, "Gagal memuat riwayat.")) } }
        }
    }

    fun search(text: String) { if (text == state.query) return; update { it.copy(query = text) }; load() }
    fun filter(refundOnly: Boolean) { if (refundOnly == state.refundOnly) return; update { it.copy(refundOnly = refundOnly) }; load() }
    fun clearMessage() = update { it.copy(message = "") }
    fun resetDialog() = update { it.copy(error = "") }
    fun showError(text: String) = update { it.copy(error = text) }
    fun close() = update { it.copy(detail = null, error = "") }

    /** "Catat masalah": a note on the open order, queued through the outbox so it survives being offline. */
    fun reportIssue(note: String) {
        val detail = state.detail ?: return
        if (note.isBlank()) return update { it.copy(error = "Isi catatan masalah.") }
        if (!claim({ it.busy }, { it.copy(busy = true, error = "") })) return
        background {
            runCatching { history.recordIssue(detail.row.orderId, note.trim()) }
                .onSuccess { sent -> update { it.copy(busy = false, issueDone = it.issueDone + 1, message = if (sent) "Masalah dicatat." else "Tersimpan di perangkat, dikirim saat tersambung.") } }
                .onFailure { e -> update { it.copy(busy = false, error = message(e, "Gagal mencatat masalah.")) } }
        }
    }

    fun open(row: Transaction) {
        update { it.copy(detail = HistoryDetail(row), error = "") }
        background {
            runCatching { history.order(row.code) to history.refunds(row.orderId) }
                .onSuccess { (order, refunds) -> update { s -> if (s.detail?.row?.orderId == row.orderId) s.copy(detail = HistoryDetail(row, order, refunds, true)) else s } }
                .onFailure { e -> update { it.copy(message = message(e, "Gagal memuat detail transaksi.")) } }
        }
    }

    /** Settles the first waiting refund of the open order; cash comes out of the drawer, QRIS needs the transfer reference. */
    fun completeRefund(method: String, reference: String) {
        val detail = state.detail ?: return
        val refund = detail.refunds.firstOrNull { it.status == "pending_return" } ?: return
        if (method == "qris" && reference.isBlank()) return update { it.copy(error = "Isi referensi transfer.") }
        if (!claim({ it.busy }, { it.copy(busy = true, error = "") })) return
        background {
            runCatching { history.completeRefund(refund.id, method, reference.trim()) }
                .onSuccess { update { it.copy(busy = false, detail = null, done = it.done + 1, message = "Pengembalian dicatat.") }; load() }
                .onFailure { e -> update { it.copy(busy = false, error = message(e, "Gagal mencatat pengembalian.")) } }
        }
    }
}
