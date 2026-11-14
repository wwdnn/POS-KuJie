package com.thekujie.pos.domain

data class QueueItem(val name: String, val quantity: Int, val made: Int, val note: String, val menuId: String = "")

data class QueueGroup(val progress: WorkGroupProgress, val items: List<QueueItem>) {
    val name: String get() = progress.groupName
    val delivered: Boolean get() = progress.totalQty > 0 && progress.deliveredQty >= progress.totalQty
    val done: Boolean get() = progress.totalQty > 0 && progress.producedQty >= progress.totalQty
    val made: Int get() = progress.producedQty
}

fun queueCode(number: Int) = "A-" + number.toString().padStart(2, '0')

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

object QueueRules {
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
