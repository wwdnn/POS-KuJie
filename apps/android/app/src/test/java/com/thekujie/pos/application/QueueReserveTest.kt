package com.thekujie.pos.application

import com.thekujie.pos.domain.*
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

private fun order(id: String, status: String, paid: Long = 0, payment: String = "unpaid", service: String = "dine_in", version: Long = 4) =
    QrisOrder(id, id, null, service, emptyList(), 0, 50000, paid, 50000 - paid, null, status, payment, "", version)

private class Pay : PaymentRepository {
    val calls = mutableListOf<String>()
    override fun verifyQris(orderId: String, reference: String, amountRp: Long) = order(orderId, "queued", amountRp).also { calls += "verify:$reference:$amountRp" }
    override fun markNotFound(orderId: String) = order(orderId, "awaiting_verification", payment = "not_found").also { calls += "mark" }
    override fun releaseReserve(orderId: String, expectedVersion: Long) { calls += "release:$orderId:$expectedVersion" }
    override fun cancelNotFound(orderId: String, reason: String) = order(orderId, "cancelled", payment = "not_found").also { calls += "cancel:$reason" }
    override fun latePayment(orderId: String, reference: String, amountRp: Long): QrisOrder = error("unused")
    override fun linkDoublePayment(orderId: String, reference: String): QrisOrder = error("unused")
    override fun refunds(orderId: String) = emptyList<QrisRefund>()
    override fun completeRefund(refundId: String, method: String, reference: String): QrisRefund = error("unused")
    override fun addCorrection(orderId: String, reason: String, kind: String, amountRp: Long, itemLines: String): QrisOrder = error("unused")
}

private class Orders(val byStatus: Map<String, List<QrisOrder>>) : OrderRepository {
    override fun list(status: String) = byStatus[status].orEmpty()
    override fun get(code: String): QrisOrder = error("unused")
}

private class NoWork : FulfillmentRepository {
    override fun queuedOrders() = emptyList<WorkOrder>()
    override fun progress(orderId: String) = emptyList<WorkGroupProgress>()
    override fun recordProduction(orderId: String, groupId: String, quantity: Int, expectedVersion: Long) {}
    override fun recordDelivery(orderId: String, groupId: String, expectedVersion: Long) {}
    override fun recordIssue(orderId: String, note: String) {}
    override fun recordDispatch(orderId: String, groupId: String, reprint: Boolean) {}
    override fun recordEmergencyNote(noteId: String, originalOrderCode: String, items: String) {}
}

class QueueReserveTest {
    private val paidReserve = order("r1", "reserve_paid", 50000, "verified", "reserve")
    private val askReserve = order("r2", "awaiting_verification", service = "reserve")
    private val table = order("t1", "awaiting_verification")
    private fun controller(pay: Pay = Pay()) =
        WorkQueueController(NoWork(), Orders(mapOf("awaiting_verification" to listOf(table, askReserve), "reserve_paid" to listOf(paidReserve))), pay).also { it.refresh() } to pay

    @Test fun reserveColumnListsPaidFirstThenWaiting() {
        val (c, _) = controller()
        assertEquals(listOf("t1"), c.state.incoming.map { it.id })
        assertEquals(listOf("r1", "r2"), c.state.reserves.map { it.id })
    }

    @Test fun pollWithSameDataDoesNotEmit() {
        val (c, _) = controller()
        var emitted = 0; c.onState = { emitted++ }
        c.refresh(); c.refresh()
        assertEquals(0, emitted)
        c.refresh(true)
        assertEquals(1, emitted)
    }

    @Test fun releaseSendsVersionAndOnlyForPaidReserve() {
        val (c, pay) = controller()
        c.openReserve(askReserve); c.releaseReserve()
        assertTrue(pay.calls.isEmpty())
        c.openReserve(paidReserve); c.releaseReserve()
        assertEquals(listOf("release:r1:4"), pay.calls)
        assertEquals(null, c.state.reserve)
    }

    @Test fun missingNeedsNoteAndCancelMarksFirst() {
        val (c, pay) = controller()
        c.openVerify(table); c.claimMissing()
        c.cancelMissing(" ")
        assertEquals("Isi alasan / catatan pemeriksaan.", c.state.formError)
        c.cancelMissing("Uang tidak masuk")
        assertEquals(listOf("mark", "cancel:Uang tidak masuk"), pay.calls)
        assertEquals(null, c.state.missing)
    }

    @Test fun cancelBlockedWhenMoneyReceived() {
        val (c, pay) = controller()
        c.openVerify(order("t2", "awaiting_verification", 10000)); c.claimMissing()
        c.cancelMissing("x")
        assertEquals("Sudah ada uang diterima. Hubungi admin sebelum membatalkan.", c.state.formError)
        assertTrue(pay.calls.isEmpty())
    }

    @Test fun verifyRequiresAllFields() {
        val (c, pay) = controller()
        c.openVerify(table)
        c.verify("REF", 50000, false)
        assertEquals("Isi referensi, nominal, dan hasil pemeriksaan.", c.state.formError)
        c.verify("REF", 50000, true)
        assertEquals(listOf("verify:REF:50000"), pay.calls)
        assertEquals(null, c.state.verify)
    }
}
