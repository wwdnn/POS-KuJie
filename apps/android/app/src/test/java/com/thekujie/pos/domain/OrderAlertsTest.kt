package com.thekujie.pos.domain

import com.thekujie.pos.data.SseParser
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class OrderAlertsTest {
    private class Ledger : AlertLedger {
        val rows = linkedMapOf<Pair<String, OrderAlertKind>, Triple<OrderAlert, Boolean, Long>>() // alert, delivered, createdAt
        var clock = 0L
        override fun firstTime(orderId: String, kind: OrderAlertKind, code: String, tableName: String?): Boolean {
            if ((orderId to kind) in rows) return false
            rows[orderId to kind] = Triple(OrderAlert(orderId, code, kind, tableName), false, clock); return true
        }
        override fun silence(orderId: String, kind: OrderAlertKind) { rows[orderId to kind] = rows.getValue(orderId to kind).copy(second = true) }
        override fun pending() = rows.values.filter { !it.second }.map { it.first }
        override fun delivered(alerts: List<OrderAlert>) = alerts.forEach { silence(it.orderId, it.kind) }
        override fun purge(before: Long) { rows.entries.removeIf { it.value.second && it.value.third < before } }
    }
    private fun table(id: String, status: String = "queued", known: Boolean = false) = OrderSignal(id, "P-$id", "table", status, "Meja 3", "", known)
    private val counter = OrderSignal("c1", "P-c1", "counter", "queued", null, "")

    @Test fun newTableOrderAlertsOnce() {
        val ledger = Ledger()
        assertEquals(1, OrderAlertRules.detect(listOf(table("a")), false, ledger).size)
        assertEquals(0, OrderAlertRules.detect(listOf(table("a")), false, ledger).size) // repeated signal/pull
    }

    @Test fun restartKeepsDedup() {
        val persisted = Ledger() // Room table survives; a fresh pipeline reuses it
        OrderAlertRules.detect(listOf(table("a")), false, persisted)
        assertEquals(0, OrderAlertRules.detect(listOf(table("a")), false, persisted).size)
    }

    @Test fun counterOrdersNeverAlert() {
        assertEquals(0, OrderAlertRules.detect(listOf(counter), false, Ledger()).size)
        // payload without `source`: staff orders carry a customer label
        assertEquals(0, OrderAlertRules.detect(listOf(counter.copy(source = "", customerLabel = "Meja 5")), false, Ledger()).size)
        assertEquals(1, OrderAlertRules.detect(listOf(table("a").copy(source = "")), false, Ledger()).size)
    }

    @Test fun bootstrapIsSilentAndRecorded() {
        val ledger = Ledger()
        assertEquals(0, OrderAlertRules.detect(listOf(table("a"), table("b", "awaiting_verification")), true, ledger).size)
        assertEquals(0, OrderAlertRules.detect(listOf(table("a"), table("b", "awaiting_verification")), false, ledger).size)
    }

    @Test fun claimAfterOrderAlertsOnceMoreAsClaim() {
        val ledger = Ledger()
        OrderAlertRules.detect(listOf(table("a", "awaiting_payment")), false, ledger)
        val claim = OrderAlertRules.detect(listOf(table("a", "awaiting_verification")), false, ledger)
        assertEquals(listOf(OrderAlertKind.PAYMENT_CLAIM), claim.map { it.kind })
        assertEquals(0, OrderAlertRules.detect(listOf(table("a", "awaiting_verification")), false, ledger).size)
    }

    @Test fun orderFirstSeenClaimedGivesOneAlert() {
        assertEquals(listOf(OrderAlertKind.PAYMENT_CLAIM), OrderAlertRules.detect(listOf(table("a", "awaiting_verification")), false, Ledger()).map { it.kind })
    }

    @Test fun preExistingOrderDoesNotAlertCreationAfterUpgrade() {
        assertEquals(0, OrderAlertRules.detect(listOf(table("a", "queued", known = true)), false, Ledger()).size)
    }

    @Test fun reserveAwaitingKitchenAlertsOnceAsKitchen() {
        val ledger = Ledger(); val r = table("r").copy(tableName = null, serviceType = "reserve")
        assertEquals(listOf(OrderAlertKind.KITCHEN_RESERVE), OrderAlertRules.detect(listOf(r.copy(orderStatus = "awaiting_kitchen")), false, ledger).map { it.kind })
        assertEquals(0, OrderAlertRules.detect(listOf(r.copy(orderStatus = "awaiting_kitchen")), false, ledger).size)
        assertEquals(0, OrderAlertRules.detect(listOf(r.copy(orderStatus = "awaiting_payment")), false, ledger).size)
        assertEquals(0, OrderAlertRules.detect(listOf(r.copy(orderStatus = "awaiting_kitchen", known = true)), true, Ledger()).size) // bootstrap silent
    }

    @Test fun deadOrdersAreSilent() {
        assertEquals(0, OrderAlertRules.detect(listOf(table("a", "expired"), table("b", "cancelled")), false, Ledger()).size)
    }

    @Test fun failedNotifyStaysPendingAndRetries() {
        val ledger = Ledger(); OrderAlertRules.detect(listOf(table("a")), false, ledger)
        var ok = false; var shown = 0
        val pipeline = OrderAlertPipeline({ shown++; if (!ok) error("SecurityException") else true }) { true }
        pipeline.flush(ledger); assertEquals(1, ledger.pending().size) // throw: nothing lost
        ok = true; pipeline.flush(ledger); assertEquals(0, ledger.pending().size); assertEquals(2, shown)
        pipeline.flush(ledger); assertEquals(2, shown) // delivered: never again
    }

    @Test fun notifierReturningFalseOrToggleOffKeepsPending() {
        val ledger = Ledger(); OrderAlertRules.detect(listOf(table("a")), false, ledger)
        OrderAlertPipeline({ false }) { true }.flush(ledger); assertEquals(1, ledger.pending().size) // permission denied
        var on = false; var shown = 0
        val pipeline = OrderAlertPipeline({ shown++; true }) { on }
        pipeline.flush(ledger); assertEquals(0, shown); assertEquals(1, ledger.pending().size) // toggle off
        on = true; pipeline.flush(ledger); assertEquals(1, shown); assertEquals(0, ledger.pending().size)
    }

    @Test fun manyPendingBecomeOneSummary() {
        val ledger = Ledger(); OrderAlertRules.detect((1..5).map { table("o$it") }, false, ledger)
        val got = mutableListOf<OrderAlert>()
        OrderAlertPipeline({ got += it; true }) { true }.flush(ledger)
        assertEquals(1, got.size); assertEquals(5, got[0].count); assertEquals("5 pesanan baru", got[0].code); assertEquals(0, ledger.pending().size)
    }

    @Test fun bootstrapAndKnownAreNeverPending() {
        val ledger = Ledger()
        OrderAlertRules.detect(listOf(table("a"), table("b", "awaiting_verification")), true, ledger)
        OrderAlertRules.detect(listOf(table("c", known = true)), false, ledger)
        assertEquals(0, ledger.pending().size)
    }

    @Test fun purgeDropsOnlyOldDelivered() {
        val ledger = Ledger(); OrderAlertRules.detect(listOf(table("old"), table("pend")), false, ledger)
        ledger.delivered(listOf(OrderAlert("old", "", OrderAlertKind.TABLE_ORDER, null)))
        ledger.clock = 10L * 24 * 3600 * 1000
        OrderAlertPipeline({ false }, { ledger.clock }) { true }.flush(ledger)
        assertEquals(listOf("pend"), ledger.rows.keys.map { it.first }) // delivered > 7 days gone, pending kept
    }

    @Test fun sseParserDispatchesEventsAndIgnoresHeartbeat() {
        val got = mutableListOf<String>()
        val p = SseParser { e, d -> got += "$e|$d" }
        listOf("event: ready", "data: {\"cursor\":\"1\"}", "", ": ping", "", "event: changes_available", "data: {\"cursor\":\"2\"}", "").forEach(p::line)
        assertEquals(listOf("ready|{\"cursor\":\"1\"}", "changes_available|{\"cursor\":\"2\"}"), got)
        assertTrue(got.size == 2)
    }
}
