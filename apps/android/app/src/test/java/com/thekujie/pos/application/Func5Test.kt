package com.thekujie.pos.application

import com.thekujie.pos.domain.*
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

private fun kitchenOrder(version: Long = 1) = QrisOrder("o1", "P-1", null, "reserve",
    listOf(QrisItem("Nasi", 1, "", emptyList(), 28000, 28000, "i1"), QrisItem("Roti", 1, "", emptyList(), 16000, 16000, "i2")),
    0, 44000, 0, 44000, null, "awaiting_kitchen", "unpaid", "", version)

private class KitchenPay(var fail: Throwable? = null) : PaymentRepository {
    val confirms = mutableListOf<Triple<String, Long, List<String>>>()
    override fun confirmReserve(orderId: String, expectedVersion: Long, unavailableItemIds: List<String>) {
        fail?.let { throw it }; confirms += Triple(orderId, expectedVersion, unavailableItemIds)
    }
    override fun verifyQris(orderId: String, reference: String, amountRp: Long): QrisOrder = error("unused")
    override fun markNotFound(orderId: String): QrisOrder = error("unused")
    override fun releaseReserve(orderId: String, expectedVersion: Long) {}
    override fun cancelNotFound(orderId: String, reason: String): QrisOrder = error("unused")
    override fun latePayment(orderId: String, reference: String, amountRp: Long): QrisOrder = error("unused")
    override fun linkDoublePayment(orderId: String, reference: String): QrisOrder = error("unused")
    override fun refunds(orderId: String) = emptyList<QrisRefund>()
    override fun completeRefund(refundId: String, method: String, reference: String): QrisRefund = error("unused")
    override fun addCorrection(orderId: String, reason: String, kind: String, amountRp: Long, itemLines: String): QrisOrder = error("unused")
}

private class KitchenOrders : OrderRepository {
    var lists = 0
    override fun list(status: String): List<QrisOrder> { if (status == "awaiting_kitchen") lists++; return emptyList() }
    override fun get(code: String): QrisOrder = error("unused")
}

private class Idle : FulfillmentRepository {
    override fun queuedOrders() = emptyList<WorkOrder>()
    override fun progress(orderId: String) = emptyList<WorkGroupProgress>()
    override fun recordProduction(orderId: String, groupId: String, quantity: Int, expectedVersion: Long) {}
    override fun recordDelivery(orderId: String, groupId: String, expectedVersion: Long) {}
    override fun recordIssue(orderId: String, note: String) {}
    override fun recordDispatch(orderId: String, groupId: String, reprint: Boolean) {}
    override fun recordEmergencyNote(noteId: String, originalOrderCode: String, items: String) {}
}

class Func5Test {
    private fun ctl(pay: KitchenPay, orders: KitchenOrders = KitchenOrders()) = WorkQueueController(Idle(), orders, pay).also { it.openReserve(kitchenOrder(7)) }

    @Test fun confirmSendsVersionAndUnavailableThenReloads() {
        val pay = KitchenPay(); val o = KitchenOrders(); val c = ctl(pay, o)
        c.confirmReserve(listOf("i2"))
        assertEquals(listOf(Triple("o1", 7L, listOf("i2"))), pay.confirms)
        assertEquals("Reserve dikonfirmasi · menunggu pembayaran.", c.state.message)
        assertNull(c.state.reserve); assertEquals(1, o.lists)
    }

    @Test fun allUnavailableSaysCancelled() {
        val c = ctl(KitchenPay()); c.confirmReserve(listOf("i1", "i2"))
        assertEquals("Semua item tidak tersedia · pesanan dibatalkan.", c.state.message)
    }

    @Test fun versionConflictReloadsAndSaysSo() {
        val o = KitchenOrders(); val c = ctl(KitchenPay(VersionConflict("x")), o)
        c.confirmReserve(emptyList())
        assertEquals("Pesanan berubah. Data dimuat ulang.", c.state.message)
        assertNull(c.state.reserve); assertEquals(1, o.lists)
    }

    @Test fun offlineKeepsDialogWithClearMessage() {
        val c = ctl(KitchenPay(OfflineException("Offline. Konfirmasi dapur butuh koneksi ke server.")))
        c.confirmReserve(emptyList())
        assertEquals("Offline. Konfirmasi dapur butuh koneksi ke server.", c.state.formError)
        assertEquals("o1", c.state.reserve?.id); assertTrue(!c.state.busy)
    }

    @Test fun paperDuplicateRules() {
        assertEquals(PaperRules.USED, PaperRules.duplicate(false, false) { true })      // server says used
        assertEquals(PaperRules.USED, PaperRules.duplicate(false, true) { false })      // queued locally
        assertNull(PaperRules.duplicate(false, false) { throw java.io.IOException() })  // offline: go on
        assertNull(PaperRules.duplicate(true, true) { true })                          // retry of same note
        assertNull(PaperRules.duplicate(false, false) { false })
    }
}
