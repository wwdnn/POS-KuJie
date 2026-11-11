package com.thekujie.pos.domain

/** FR121: what the cashier is told about. Counter/manual orders are made by staff, so they never alert. */
enum class OrderAlertKind(val key: String) { TABLE_ORDER("table_order"), PAYMENT_CLAIM("payment_claim") }

data class OrderSignal(val orderId: String, val code: String, val source: String, val orderStatus: String, val tableName: String?, val customerLabel: String, val known: Boolean = false)

data class OrderAlert(val orderId: String, val code: String, val kind: OrderAlertKind, val tableName: String?)

/** Durable dedup store (Room). [firstTime] records the pair and returns true only on the first call. */
interface AlertLedger { fun firstTime(orderId: String, kind: OrderAlertKind): Boolean }

fun interface AlertNotifier { fun show(alert: OrderAlert) }

object OrderAlertRules {
    /** The sync payload carries no `source` yet: staff orders always have a customer label (T090), customer web orders never do. */
    fun origin(s: OrderSignal): String = s.source.ifBlank { if (s.customerLabel.isNotBlank()) "counter" else "table" }

    private fun kinds(s: OrderSignal): List<OrderAlertKind> = when {
        origin(s) != "table" || s.orderStatus == "expired" || s.orderStatus == "cancelled" -> emptyList()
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
            val fresh = kinds(s).filter { ledger.firstTime(s.orderId, it) }.filterNot { s.known && it == OrderAlertKind.TABLE_ORDER }
            if (bootstrap || fresh.isEmpty()) continue
            out += OrderAlert(s.orderId, s.code, fresh.last(), s.tableName)
        }
        return out
    }
}

/** Delivery never throws: a denied permission or notifier failure must not break sync. */
class OrderAlertPipeline(private val notifier: AlertNotifier, private val enabled: () -> Boolean) {
    fun deliver(alerts: List<OrderAlert>) {
        if (alerts.isEmpty() || !runCatching(enabled).getOrDefault(false)) return
        alerts.forEach { runCatching { notifier.show(it) } }
    }
}
