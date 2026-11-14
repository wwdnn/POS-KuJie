package com.thekujie.pos.application

import com.thekujie.pos.domain.*
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

private fun waiting(id: String, service: String = "dine_in") =
    QrisOrder(id, id, null, service, emptyList(), 0, 50000, 0, 50000, null, "awaiting_verification", "unpaid", "", 1)

private class FocusWaiting(val rows: List<QrisOrder>) : OrderRepository {
    override fun list(status: String) = if (status == "awaiting_verification") rows else emptyList()
    override fun get(code: String): QrisOrder = error("unused")
}

private class FocusIdle : FulfillmentRepository {
    override fun queuedOrders() = emptyList<WorkOrder>()
    override fun progress(orderId: String) = emptyList<WorkGroupProgress>()
    override fun recordProduction(orderId: String, groupId: String, quantity: Int, expectedVersion: Long) {}
    override fun recordDelivery(orderId: String, groupId: String, expectedVersion: Long) {}
    override fun recordIssue(orderId: String, note: String) {}
    override fun recordDispatch(orderId: String, groupId: String, reprint: Boolean) {}
    override fun recordEmergencyNote(noteId: String, originalOrderCode: String, items: String) {}
}

/** Notification tap on a payment claim opens that order's verify popup in Antrean, even if the order is not loaded yet. */
class QueueFocusTest {
    private val payments = java.lang.reflect.Proxy.newProxyInstance(PaymentRepository::class.java.classLoader, arrayOf(PaymentRepository::class.java)) { _, _, _ -> error("unused") } as PaymentRepository

    @Test fun focusOpensVerifyForTheTappedOrderAmongSeveral() {
        val c = WorkQueueController(FocusIdle(), FocusWaiting(listOf(waiting("a"), waiting("b"), waiting("r", "reserve"))), payments)
        c.focus("b")
        assertEquals("b", c.state.verify?.id)
        c.closePopups(); c.focus("r")
        assertEquals("r", c.state.verify?.id)
    }

    @Test fun focusWaitsForTheOrderThenOpensOnce() {
        var rows = emptyList<QrisOrder>()
        val c = WorkQueueController(FocusIdle(), object : OrderRepository { override fun list(status: String) = if (status == "awaiting_verification") rows else emptyList(); override fun get(code: String): QrisOrder = error("x") }, payments)
        c.focus("late"); assertNull(c.state.verify)
        rows = listOf(waiting("late")); c.refresh()
        assertEquals("late", c.state.verify?.id)
        c.closePopups(); c.refresh(true)
        assertNull(c.state.verify)
    }
}
