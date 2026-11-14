package com.thekujie.pos.domain

data class QrisOption(val name: String, val priceRp: Long)
data class QrisItem(val name: String, val quantity: Int, val notes: String, val options: List<QrisOption>, val unitPriceRp: Long, val lineTotalRp: Long, val id: String = "", val menuId: String = "")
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
    /** Epoch millis from the server `created_at`; 0 when the payload has none (waiting time then hidden). */
    val createdAt: Long = 0,
) {
    /** Cashier-facing name: table first, then the FR122 label, else the code. */
    val displayName: String get() = tableName?.let { "Meja $it" } ?: customerLabel.ifBlank { code }
}

data class QrisRefund(val id: String, val amountRp: Long, val reason: String, val status: String, val doneMethod: String, val doneRef: String)

/** Admin correction: a record linked to a paid order; the order and its payments stay as they were. */
data class OrderCorrection(val id: String, val kind: String, val reason: String, val amountRp: Long)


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

data class WorkItem(val name: String, val quantity: Int, val notes: String, val options: List<String>, val groupId: String, val menuId: String = "")
data class WorkOrder(val id: String, val code: String, val queueNumber: Int?, val tableName: String?, val items: List<WorkItem>, val serviceType: String = "", val customerLabel: String = "")

/**
 * Pure ticket text. The same code renders the real print and the Pengaturan preview, so what the admin sees is what prints.
 * Every user-typed string loses its control characters (ESC, GS, LF...) before it can reach the printer, and wrapping counts code points.
 */
object TicketBuilder {
    const val WIDTH = 32
    /** Image lines: the encoder swaps them for a raster, the preview shows them as text. */
    const val LOGO = "[LOGO]"
    fun qrMarker(url: String) = "[QR:${clean(url)}]"
    fun isImageMarker(line: String) = line == LOGO || (line.startsWith("[QR:") && line.endsWith("]"))

    private fun clean(s: String) = TextRules.stripControl(s)

    /** [template] null (never synced, offline first run): header is the group id, no footer, exactly the pre-template ticket. */
    fun kitchenTicket(order: WorkOrder, groupName: String, reprint: Boolean, template: TicketTemplate? = null): List<String> {
        val lines = mutableListOf<String>()
        if (reprint) lines.add("*** CETAK ULANG ***")
        lines.add(order.queueNumber?.let { "ANTREAN $it" } ?: clean(order.code))
        lines.addAll(placeLines(order.tableName, order.customerLabel, order.serviceType == "takeaway", "BAWA PULANG", WIDTH))
        val title = template?.title?.let { TextRules.trim(clean(it)) }.orEmpty().ifEmpty { clean(groupName) }
        lines.addAll(TextRules.chunk("== $title ==", WIDTH))
        for (item in order.items) {
            if (item.groupId.ifBlank { "umum" } != groupName) continue
            lines.add("${item.quantity}x ${clean(item.name)}")
            if (item.notes.isNotBlank()) lines.add("   catatan: ${clean(item.notes)}")
            item.options.forEach { lines.add("   + ${clean(it)}") }
        }
        template?.footer?.let { TextRules.trim(clean(it)) }?.takeIf { it.isNotEmpty() }?.let { lines.addAll(TextRules.chunk(it, WIDTH)) }
        return lines
    }

    /** Fixed sample order for the Pengaturan > Kelompok kerja preview; same renderer as the real print. */
    fun previewKitchen(groupId: String, template: TicketTemplate?): List<String> = kitchenTicket(
        WorkOrder("preview", "P-0042", 12, "5", listOf(WorkItem("Kopi susu", 2, "", listOf("Es"), groupId), WorkItem("Roti bakar cokelat keju", 1, "kurang manis", emptyList(), groupId))),
        groupId, false, template)

    /** Staff-driven reprint of a stored ticket: same lines, same queue number, marker on top once. */
    fun withReprintMarker(lines: List<String>): List<String> =
        if (lines.any { it.contains("CETAK ULANG") }) lines else listOf("*** CETAK ULANG ***") + lines

    /** FR122: a counter order has no table, so its label names the table (dine in) or the customer (takeaway). */
    private fun placeLines(table: String?, label: String, takeaway: Boolean, fallback: String, width: Int): List<String> {
        val name = clean(label)
        return when {
            table != null -> listOf("MEJA ${clean(table)}")
            TextRules.trim(name).isEmpty() -> listOf(fallback)
            takeaway -> listOf("BAWA PULANG", "A/N $name")
            else -> listOf("MEJA $name")
        }.flatMap { TextRules.chunk(it, width) }
    }

    private fun rp(value: Long) = "Rp" + "%,d".format(value).replace(',', '.')

    /** [left] wraps to [width]; [right] sticks to the right edge of the last piece, or gets its own line when it does not fit. */
    private fun pair(left: String, right: String, width: Int): List<String> {
        val parts = TextRules.chunk(clean(left), width).ifEmpty { listOf("") }
        val last = parts.last()
        val gap = width - TextRules.length(right) - TextRules.length(last)
        return if (gap >= 1) parts.dropLast(1) + (last + " ".repeat(gap) + right) else parts + right.padStart(width)
    }

    private fun center(text: String, width: Int): List<String> = TextRules.chunk(clean(text), width).map { row ->
        " ".repeat(((width - TextRules.length(row)) / 2).coerceAtLeast(0)) + row
    }

    /** Customer receipt from a real order; [time] is already formatted by the caller. [template] decides header, footer, optional lines and width. */
    fun receipt(order: QrisOrder, time: String, reprint: Boolean, template: ReceiptTemplate = ReceiptTemplate.LEGACY, cashier: String = ""): List<String> {
        val w = template.width
        val lines = mutableListOf<String>()
        if (reprint) lines.add("*** CETAK ULANG ***")
        if (template.showLogo && template.logoMediaId.isNotBlank()) lines.add(LOGO)
        lines.addAll(center(template.cafeName, w))
        template.address.split("\n").filter { it.isNotBlank() }.forEach { lines.addAll(center(it, w)) }
        lines.add(clean(order.code) + if (time.isBlank()) "" else "  $time")
        if (template.showQueue) order.queueNumber?.let { lines.add("ANTREAN $it") }
        if (template.showTableOrName) lines.addAll(placeLines(order.tableName, order.customerLabel, order.serviceType == "takeaway", if (order.serviceType == "takeaway") "BAWA PULANG" else "DINE IN", w))
        if (template.showCashier && cashier.isNotBlank()) lines.addAll(TextRules.chunk("Kasir: ${clean(cashier)}", w))
        lines.add("-".repeat(w))
        for (item in order.items) {
            lines.addAll(pair("${item.quantity}x ${item.name}", rp(item.lineTotalRp), w))
            item.options.forEach { lines.addAll(TextRules.chunk("   + ${clean(it.name)}", w)) }
            if (item.notes.isNotBlank()) lines.addAll(TextRules.chunk("   catatan: ${clean(item.notes)}", w))
        }
        if (order.takeawayFeeRp > 0) lines.addAll(pair("Biaya bungkus", rp(order.takeawayFeeRp), w))
        lines.add("-".repeat(w))
        lines.addAll(pair("TOTAL", rp(order.totalDueRp), w))
        if (order.paidRp > 0) lines.addAll(pair("Dibayar", rp(order.paidRp), w))
        template.footer.split("\n").filter { it.isNotBlank() }.forEach { lines.addAll(center(it, w)) }
        return lines
    }

    /** Fixed sample order for the Pengaturan preview. */
    fun previewReceipt(template: ReceiptTemplate, cashier: String = "Dinda"): List<String> = receipt(
        QrisOrder("preview", "P-0042", "5", "dine_in",
            listOf(QrisItem("Kopi susu", 2, "", listOf(QrisOption("Es", 0)), 18000, 36000), QrisItem("Roti bakar cokelat keju", 1, "kurang manis", emptyList(), 22000, 22000)),
            0, 58000, 58000, 0, 12), "10.00", false, template, cashier)
}
