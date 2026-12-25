package com.thekujie.pos.domain

data class QueueItem(val name: String, val quantity: Int, val made: Int, val note: String, val menuId: String = "")

data class QueueGroup(val progress: WorkGroupProgress, val items: List<QueueItem>) {
    val name: String get() = progress.groupName
    val delivered: Boolean get() = progress.totalQty > 0 && progress.deliveredQty >= progress.totalQty
    val done: Boolean get() = progress.totalQty > 0 && progress.producedQty >= progress.totalQty
    val made: Int get() = progress.producedQty
}

fun queueCode(number: Int) = number.toString()

data class QueueEntry(val order: WorkOrder, val groups: List<QueueGroup>) {
    val code: String get() = order.queueNumber?.let(::queueCode) ?: order.code
    val place: String get() = order.tableName ?: order.customerLabel.ifBlank { null } ?: if (order.serviceType == "takeaway") "Takeaway" else "Dine-in"
    val ready: Boolean get() = groups.any { it.done && !it.delivered }
    val complete: Boolean get() = groups.isNotEmpty() && groups.all { it.delivered }

    /** Mockup row badge: whole order ready, or which groups can be handed over, else still being made. */
    val statusLabel: String get() = when {
        !ready -> "Sedang dibuat"
        groups.all { it.done || it.delivered } -> "Siap diserahkan"
        else -> groups.filter { it.done && !it.delivered }.joinToString(" & ") { it.name } + " siap diantar"
    }
    val summary: String get() = groups.joinToString(" · ") { "${it.name} ${if (it.delivered) "✓" else "${it.progress.producedQty}/${it.progress.totalQty}"}" }
}

/** "Perlu diperiksa (n)": the admin quarantine count; plain label until the count is known. */
fun reviewLabel(count: Int?) = "Perlu diperiksa" + (count?.let { " ($it)" } ?: "")

object QueueRules {
    /** Whole minutes since the server created the order; null when unknown. */
    fun waitMinutes(createdMs: Long?, nowMs: Long): Int? = createdMs?.takeIf { it > 0 }?.let { ((nowMs - it).coerceAtLeast(0) / 60_000).toInt() }

    fun waitLabel(minutes: Int?): String = when {
        minutes == null -> ""
        minutes < 1 -> "baru"
        minutes < 60 -> "$minutes mnt"
        minutes < 24 * 60 -> "${minutes / 60} j ${minutes % 60} mnt"
        else -> "${minutes / 1440} hari"
    }

    /** "+2" beside the code when the order holds more than one item line; empty for one. */
    const val FIRST_PAGE = 12
    fun moreLabel(lines: Int) = if (lines > 1) "+${lines - 1}" else ""

    /** "1× Americano, 2× Roti"; the view ellipsizes it. */
    fun itemSummary(lines: List<Pair<Int, String>>) = lines.joinToString(", ") { "${it.first}× ${it.second}" }

    /** Scroll indicator: "1–4 dari 9", empty when everything is visible. */
    fun rangeLabel(first: Int, last: Int, total: Int) = if (total <= 0 || (first <= 1 && last >= total)) "" else if (first == last) "$first dari $total" else "$first–$last dari $total"

    /** Dock title: only direct (non-reserve) orders waiting for a payment check; reserves are the "Reserve (n)" chip, expired/cancelled the "terlambat" chip. Disjoint sets. */
    fun directLabel(count: Int) = "Pesanan langsung ($count)"

    /** Splits the awaiting-verification list: direct orders stay in the dock, reserve orders join the Reserve column (after kitchen and paid reserves). */
    fun split(waiting: List<QrisOrder>, kitchen: List<QrisOrder>, paid: List<QrisOrder>): Pair<List<QrisOrder>, List<QrisOrder>> =
        waiting.filter { it.serviceType != "reserve" } to (kitchen + paid + waiting.filter { it.serviceType == "reserve" })

    /** Board pager: first row of the next/previous page of `shown` whole rows, clamped to the list. */
    fun pageFirst(first: Int, shown: Int, total: Int, delta: Int) = (first + delta * shown.coerceAtLeast(1)).coerceIn(0, (total - 1).coerceAtLeast(0))

    /** Count pills: zero (or unknown) is dimmed, anything above stands out. */
    fun dim(count: Int?) = count == null || count <= 0

    /** Shows [n] more portions made in one group before the server confirms (the server answer replaces it). */
    fun bump(entries: List<QueueEntry>, orderId: String, groupId: String, n: Int): List<QueueEntry> = entries.map { e ->
        if (e.order.id != orderId) e else e.copy(groups = e.groups.map { g ->
            if (g.progress.groupId != groupId) g else {
                val produced = (g.progress.producedQty + n).coerceAtMost(g.progress.totalQty)
                var left = produced
                QueueGroup(g.progress.copy(producedQty = produced), g.items.map { it.copy(made = minOf(left, it.quantity).also { m -> left -= m }) })
            }
        })
    }

    private val groupOrder = listOf("dapur", "bar")

    fun label(groupId: String) = groupId.replaceFirstChar { it.uppercase() }

    /**
     * The server counts progress per work group, not per item: the first items fill first, so the
     * item chips (0/2, 1/1) are derived from the group total and always add up to it.
     */
    fun entry(order: WorkOrder, progress: List<WorkGroupProgress>): QueueEntry {
        val byGroup = order.items.groupBy { it.groupId.ifBlank { "umum" } }
        val real = progress.associateBy { it.groupId }
        val groups = byGroup.map { (id, items) ->
            val base = real[id] ?: WorkGroupProgress(order.id, order.code, order.queueNumber, id, id, items.sumOf { it.quantity }, 0, 0)
            val named = base.copy(groupName = label(id))
            var left = named.producedQty
            QueueGroup(named, items.map { item ->
                val made = minOf(left, item.quantity).also { left -= it }
                QueueItem(item.name, item.quantity, made, (item.options + listOfNotNull(item.notes.takeIf { it.isNotBlank() })).joinToString(" · ").ifBlank { "Reguler" }, item.menuId)
            })
        }
        return QueueEntry(order, groups.sortedBy { groupOrder.indexOf(it.progress.groupId).let { i -> if (i < 0) 99 else i } })
    }
}
