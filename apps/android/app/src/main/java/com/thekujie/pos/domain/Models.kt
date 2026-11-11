package com.thekujie.pos.domain

data class QrisOption(val name: String, val priceRp: Long)
data class QrisItem(val name: String, val quantity: Int, val notes: String, val options: List<QrisOption>, val unitPriceRp: Long, val lineTotalRp: Long)
data class QrisOrder(
    val id: String,
    val code: String,
    val tableName: String?,
    val serviceType: String,
    val items: List<QrisItem>,
    val takeawayFeeRp: Long,
    val totalDueRp: Long,
    val paidRp: Long,
    val remainingDueRp: Long,
    val queueNumber: Int?,
    val orderStatus: String = "awaiting_verification",
    val paymentStatus: String = "unpaid",
    val cancelReason: String = "",
    val version: Long = 0,
    val customerLabel: String = "",
) {
    /** Cashier-facing name: table first, then the FR122 label, else the code. */
    val displayName: String get() = tableName?.let { "Meja $it" } ?: customerLabel.ifBlank { code }
}

data class QrisRefund(val id: String, val amountRp: Long, val reason: String, val status: String, val doneMethod: String, val doneRef: String)


data class Staff(val id: String, val username: String, val name: String, val role: StaffRole)
data class SessionInfo(val id: String, val status: SessionStatus, val openingCashRp: Long, val closingCashRp: Long?)
data class MenuEntry(
    val id: String, val name: String, val priceRp: Long,
    val categoryId: String = "", val imageUrl: String = "", val optionGroupIds: List<String> = emptyList(),
    val available: Boolean = true, val workGroupId: String = "", val version: Long = 0,
    /** Admin list only: inactive menus (FR88) and the fields an edit must send back unchanged. */
    val active: Boolean = true, val displayOrder: Int = 0, val description: String = "", val mediaId: String = "",
)
data class MenuCategory(val id: String, val name: String)
data class OptionChoice(val id: String, val name: String, val priceRp: Long)
/** [required] groups need at least [min] picks; [max] == 1 renders as radio, otherwise checkboxes. */
data class OptionGroup(val id: String, val name: String, val min: Int, val max: Int, val choices: List<OptionChoice>, val active: Boolean = true, val version: Long = 0) {
    val required get() = min >= 1
}
data class Catalog(val categories: List<MenuCategory>, val items: List<MenuEntry>, val groups: List<OptionGroup>)
data class PosSettings(val roundingMode: String, val roundingMultipleRp: Long, val takeawayFeeRp: Long)
data class ClosingBarrier(val code: String, val place: String)
data class ClosingStatus(val barriers: List<ClosingBarrier>, val expectedRp: Long) { val barrierCount get() = barriers.size }

/** Final close result. [Closed] is also the answer for a session someone already closed (retry-safe). */
sealed interface CloseOutcome {
    data object Closed : CloseOutcome
    data class Blocked(val barriers: List<ClosingBarrier>) : CloseOutcome
    data class Failed(val message: String) : CloseOutcome
}

/**
 * Closing count kept locally (offline draft). [countId] is stable per attempt; [countSent] flips once the server
 * may have stored it, because the server insert is not replay-safe: a retry then goes straight to close.
 */
data class ClosingDraft(val sessionId: String, val countId: String, val physicalRp: Long, val note: String, val countSent: Boolean = false)

sealed interface OpenOutcome {
    data class Opened(val session: SessionInfo) : OpenOutcome
    data object AlreadyOpen : OpenOutcome
    data class Failed(val message: String) : OpenOutcome
}

data class SaleLine(val menuId: String, val quantity: Int, val optionIds: List<String>, val notes: String)

/** [actionId] and [orderId] are minted once per sale attempt; retries and the offline fallback reuse them. */
data class CashSaleDraft(
    val actionId: String,
    val orderId: String,
    val serviceType: String,
    val items: List<SaleLine>,
    val acceptedTotalRp: Long,
    val cashTenderedRp: Long,
    val customerLabel: String = "",
) {
    fun sameContent(other: CashSaleDraft) = copy(actionId = other.actionId, orderId = other.orderId) == other
}

/** Server definitively refused the sale: nothing was applied, so the draft may be discarded. */
class SaleRejected(message: String) : Exception(message)

sealed interface SaleOutcome {
    data class Accepted(val queueNumber: Int?) : SaleOutcome
    data object Queued : SaleOutcome
}

data class WorkItem(val name: String, val quantity: Int, val notes: String, val options: List<String>, val groupId: String)
data class WorkOrder(val id: String, val code: String, val queueNumber: Int?, val tableName: String?, val items: List<WorkItem>, val serviceType: String = "", val customerLabel: String = "")

/** Pure ECO80BT 58mm ticket text. */
object TicketBuilder {
    const val WIDTH = 32

    fun kitchenTicket(order: WorkOrder, groupName: String, reprint: Boolean): List<String> {
        val lines = mutableListOf<String>()
        if (reprint) lines.add("*** CETAK ULANG ***")
        lines.add(order.queueNumber?.let { "ANTREAN $it" } ?: order.code)
        lines.addAll(placeLines(order.tableName, order.customerLabel, order.serviceType == "takeaway", "BAWA PULANG"))
        lines.add("== $groupName ==")
        for (item in order.items) {
            if (item.groupId.ifBlank { "umum" } != groupName) continue
            lines.add("${item.quantity}x ${item.name}")
            if (item.notes.isNotBlank()) lines.add("   catatan: ${item.notes}")
            item.options.forEach { lines.add("   + $it") }
        }
        return lines
    }

    /** Staff-driven reprint of a stored ticket: same lines, same queue number, marker on top once. */
    fun withReprintMarker(lines: List<String>): List<String> =
        if (lines.any { it.contains("CETAK ULANG") }) lines else listOf("*** CETAK ULANG ***") + lines

    /** FR122: a counter order has no table, so its label names the table (dine in) or the customer (takeaway). */
    private fun placeLines(table: String?, label: String, takeaway: Boolean, fallback: String): List<String> = when {
        table != null -> listOf("MEJA $table")
        label.isBlank() -> listOf(fallback)
        takeaway -> listOf("BAWA PULANG", "A/N $label")
        else -> listOf("MEJA $label")
    }.flatMap { it.chunked(WIDTH) }

    private fun rp(value: Long) = "Rp" + "%,d".format(value).replace(',', '.')

    private fun pair(left: String, right: String): String {
        val gap = WIDTH - right.length - left.length
        return if (gap >= 1) left + " ".repeat(gap) + right else left + "\n" + right.padStart(WIDTH)
    }

    /** Customer receipt from a real order; [time] is already formatted by the caller. */
    fun receipt(order: QrisOrder, time: String, reprint: Boolean): List<String> {
        val lines = mutableListOf<String>()
        if (reprint) lines.add("*** CETAK ULANG ***")
        lines.add("TheKujie")
        lines.add(order.code + if (time.isBlank()) "" else "  $time")
        order.queueNumber?.let { lines.add("ANTREAN $it") }
        lines.addAll(placeLines(order.tableName, order.customerLabel, order.serviceType == "takeaway", if (order.serviceType == "takeaway") "BAWA PULANG" else "DINE IN"))
        lines.add("-".repeat(WIDTH))
        for (item in order.items) {
            lines.addAll(pair("${item.quantity}x ${item.name}", rp(item.lineTotalRp)).split("\n"))
            item.options.forEach { lines.add("   + ${it.name}") }
            if (item.notes.isNotBlank()) lines.add("   catatan: ${item.notes}")
        }
        if (order.takeawayFeeRp > 0) lines.add(pair("Biaya bungkus", rp(order.takeawayFeeRp)))
        lines.add("-".repeat(WIDTH))
        lines.add(pair("TOTAL", rp(order.totalDueRp)))
        if (order.paidRp > 0) lines.add(pair("Dibayar", rp(order.paidRp)))
        lines.add("Terima kasih")
        return lines
    }
}
