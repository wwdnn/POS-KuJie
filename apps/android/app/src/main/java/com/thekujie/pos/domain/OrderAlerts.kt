package com.thekujie.pos.domain

/** FR121: what the cashier is told about. Counter/manual orders are made by staff, so they never alert. */
enum class OrderAlertKind(val key: String) { TABLE_ORDER("table_order"), PAYMENT_CLAIM("payment_claim"), KITCHEN_RESERVE("kitchen_reserve") }

data class OrderSignal(val orderId: String, val code: String, val source: String, val orderStatus: String, val tableName: String?, val customerLabel: String, val known: Boolean = false, val serviceType: String = "")

/** [count] > 1: one summary notification ("N pesanan baru") instead of one per order. */
data class OrderAlert(val orderId: String, val code: String, val kind: OrderAlertKind, val tableName: String?, val count: Int = 1)

/**
 * Durable dedup + delivery store (Room). [firstTime] records the pair as pending and returns true only on the first call;
 * a pair stays pending until [delivered] says the notification was really posted (or [silence] says it never should be).
 */
interface AlertLedger {
    fun firstTime(orderId: String, kind: OrderAlertKind, code: String, tableName: String?): Boolean
    fun silence(orderId: String, kind: OrderAlertKind)
    fun pending(): List<OrderAlert>
    fun delivered(alerts: List<OrderAlert>)
    /** Drops delivered rows created before [before] (epoch ms). */
    fun purge(before: Long)
}

/** Returns true only when the notification was actually posted; false (no permission, platform error) keeps the alert pending. */
fun interface AlertNotifier { fun show(alert: OrderAlert): Boolean }

object OrderAlertRules {
    /** The sync payload carries no `source` yet: staff orders always have a customer label (T090), customer web orders never do. */
    fun origin(s: OrderSignal): String = s.source.ifBlank { if (s.customerLabel.isNotBlank()) "counter" else "table" }

    private fun kinds(s: OrderSignal): List<OrderAlertKind> = when {
        origin(s) != "table" || s.orderStatus == "expired" || s.orderStatus == "cancelled" -> emptyList()
        // Reserve has no table: the kitchen must confirm stock first; a later claim is still a claim.
        s.serviceType == "reserve" -> when (s.orderStatus) { "awaiting_kitchen" -> listOf(OrderAlertKind.KITCHEN_RESERVE); "awaiting_verification" -> listOf(OrderAlertKind.PAYMENT_CLAIM); else -> emptyList() }
        s.orderStatus == "awaiting_verification" -> listOf(OrderAlertKind.TABLE_ORDER, OrderAlertKind.PAYMENT_CLAIM)
        else -> listOf(OrderAlertKind.TABLE_ORDER)
    }

    /**
     * Rules: a (order, kind) pair alerts once, ever. [bootstrap] (first full pull or epoch reset) is history:
     * pairs are recorded so they never alert later, but nothing is returned. An order first seen already claimed
     * yields one alert (the claim), not two.
     */
    fun detect(signals: List<OrderSignal>, bootstrap: Boolean, ledger: AlertLedger): List<OrderAlert> {
        val out = mutableListOf<OrderAlert>()
        for (s in signals) {
            // An order already on the device before this ledger existed is not new: record it, never alert its creation.
            val fresh = kinds(s).filter { ledger.firstTime(s.orderId, it, s.code, s.tableName) }
            val loud = fresh.filterNot { bootstrap || (s.known && it == OrderAlertKind.TABLE_ORDER) }.lastOrNull()
            // Only the last loud kind is delivered; everything else recorded now is history and must not stay pending.
            fresh.filter { it != loud }.forEach { ledger.silence(s.orderId, it) }
            if (loud != null) out += OrderAlert(s.orderId, s.code, loud, s.tableName)
        }
        return out
    }
}

/**
 * Delivery never throws and never loses an alert: [flush] posts what the ledger still holds as pending and marks it
 * delivered only after the notifier confirmed. Toggle off or missing permission leave it pending for the next flush.
 */
class OrderAlertPipeline(private val notifier: AlertNotifier, private val now: () -> Long = System::currentTimeMillis, private val enabled: () -> Boolean) {
    fun flush(ledger: AlertLedger) {
        runCatching { ledger.purge(now() - PURGE_AFTER_MS) }
        if (!runCatching(enabled).getOrDefault(false)) return
        val pending = runCatching { ledger.pending() }.getOrDefault(emptyList())
        if (pending.isEmpty()) return
        if (pending.size <= MAX_SEPARATE) pending.forEach { if (runCatching { notifier.show(it) }.getOrDefault(false)) runCatching { ledger.delivered(listOf(it)) } }
        else if (runCatching { notifier.show(OrderAlert("", "${pending.size} pesanan baru", OrderAlertKind.TABLE_ORDER, null, pending.size)) }.getOrDefault(false)) runCatching { ledger.delivered(pending) }
    }

    companion object { const val MAX_SEPARATE = 3; const val PURGE_AFTER_MS = 7L * 24 * 3600 * 1000 }
}
