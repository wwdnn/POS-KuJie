package com.thekujie.pos.application

import com.thekujie.pos.domain.QuarantineItem

data class QuarantineState(
    val items: List<QuarantineItem>? = null,
    val selected: String? = null,
    val busy: Boolean = false,
    val error: String = "",
    val message: String = "",
)

/** FR96: admin reviews offline actions the server archived. Online only; every failure is shown, never swallowed. */
class QuarantineController(
    private val repository: QuarantineRepository,
    runner: (() -> Unit) -> Unit = { it() },
) : Controller<QuarantineState>(QuarantineState(), runner) {

    fun load() = background {
        runCatching { repository.list("quarantined") }.fold(
            { rows -> update { it.copy(items = rows, selected = it.selected?.takeIf { id -> rows.any { r -> r.actionId == id } }, error = "") } },
            { e -> update { it.copy(items = it.items ?: emptyList(), error = message(e, "Gagal memuat karantina.")) } },
        )
    }

    fun select(actionId: String?) = update { it.copy(selected = actionId, error = "") }
    fun clearMessage() = update { it.copy(message = "") }

    /** [approved] true = Setujui. The server only records the decision; it never replays the action. */
    fun resolve(actionId: String, approved: Boolean, note: String) {
        if (note.length > 500) return update { it.copy(error = "Catatan maksimal 500 karakter.") }
        if (!claim({ it.busy }, { it.copy(busy = true, error = "") })) return
        background {
            runCatching { repository.resolve(actionId, if (approved) "approved" else "rejected", note.trim()) }.fold({
                update { it.copy(busy = false, selected = null, message = if (approved) "Disetujui. Catat ulang transaksi lewat tindakan biasa bila perlu." else "Ditolak dan dicatat.") }
                load()
            }, { e -> update { it.copy(busy = false, error = message(e, "Gagal menyimpan keputusan.")) } })
        }
    }
}
