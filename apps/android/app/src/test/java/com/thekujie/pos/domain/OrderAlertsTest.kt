package com.thekujie.pos.domain

import com.thekujie.pos.data.SseParser
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class OrderAlertsTest {
    private class Ledger : AlertLedger {
        val seen = mutableSetOf<Pair<String, OrderAlertKind>>()
        override fun firstTime(orderId: String, kind: OrderAlertKind) = seen.add(orderId to kind)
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

    @Test fun deadOrdersAreSilent() {
        assertEquals(0, OrderAlertRules.detect(listOf(table("a", "expired"), table("b", "cancelled")), false, Ledger()).size)
    }

    @Test fun deniedPermissionOrFailingNotifierNeverThrows() {
        val alerts = listOf(OrderAlert("a", "P-a", OrderAlertKind.TABLE_ORDER, null))
        var shown = 0
        OrderAlertPipeline({ shown++; error("SecurityException: permission denied") }) { true }.deliver(alerts + alerts)
        assertEquals(2, shown) // each tried, none escaped
        OrderAlertPipeline({ shown++ }) { false }.deliver(alerts)
        assertEquals(2, shown) // toggle off: silent
        OrderAlertPipeline({ shown++ }) { error("prefs") }.deliver(alerts)
        assertEquals(2, shown)
    }

    @Test fun sseParserDispatchesEventsAndIgnoresHeartbeat() {
        val got = mutableListOf<String>()
        val p = SseParser { e, d -> got += "$e|$d" }
        listOf("event: ready", "data: {\"cursor\":\"1\"}", "", ": ping", "", "event: changes_available", "data: {\"cursor\":\"2\"}", "").forEach(p::line)
        assertEquals(listOf("ready|{\"cursor\":\"1\"}", "changes_available|{\"cursor\":\"2\"}"), got)
        assertTrue(got.size == 2)
    }
}
