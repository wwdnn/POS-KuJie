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

/** Late payment moved into the shell: expired/not-found orders list, then one call records the money. */
class QueueLateTest {
    private val calls = mutableListOf<String>()
    private val payments = java.lang.reflect.Proxy.newProxyInstance(PaymentRepository::class.java.classLoader, arrayOf(PaymentRepository::class.java)) { _, m, a ->
        if (m.name == "latePayment") { calls += "late:${a!![1]}:${a[2]}"; waiting("x") } else error("unused")
    } as PaymentRepository
    private val orders = object : OrderRepository {
        override fun list(status: String) = when (status) { "expired" -> listOf(waiting("x")); "cancelled" -> listOf(waiting("y"), waiting("z").copy(paymentStatus = "not_found")); else -> emptyList() }
        override fun get(code: String): QrisOrder = error("x")
    }

    @Test fun listsExpiredAndNotFoundCancelledOnly() {
        val c = WorkQueueController(FocusIdle(), orders, payments)
        c.openClosedList()
        assertEquals(listOf("x", "z"), c.state.closedRows?.map { it.id })
    }

    @Test fun lateNeedsReferenceAndAmountThenRecords() {
        val c = WorkQueueController(FocusIdle(), orders, payments)
        c.openLate(waiting("x"))
        c.latePayment(" ", 5000); assertEquals(emptyList(), calls)
        c.latePayment("R1", 0); assertEquals(emptyList(), calls)
        c.latePayment("R1", 5000)
        assertEquals(listOf("late:R1:5000"), calls); assertNull(c.state.late)
    }
}

/** Antrean: tapping an order opens its detail popup; closing it leaves the board as is; the view mode is plain state. */
class QueueDetailTest {
    private val payments = java.lang.reflect.Proxy.newProxyInstance(PaymentRepository::class.java.classLoader, arrayOf(PaymentRepository::class.java)) { _, _, _ -> error("unused") } as PaymentRepository

    @Test fun selectOpensDetailAndCloseHidesIt() {
        val c = WorkQueueController(FocusIdle(), FocusWaiting(emptyList()), payments)
        assertEquals(false, c.state.detail)
        c.select("x"); assertEquals(true, c.state.detail)
        c.closeDetail(); assertEquals(false, c.state.detail)
    }

    @Test fun listModeToggles() {
        val c = WorkQueueController(FocusIdle(), FocusWaiting(emptyList()), payments)
        c.setList(true); assertEquals(true, c.state.list)
        c.setList(false); assertEquals(false, c.state.list)
    }
}
