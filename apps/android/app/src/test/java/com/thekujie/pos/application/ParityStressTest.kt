package com.thekujie.pos.application

import com.thekujie.pos.data.ApiParsers
import com.thekujie.pos.data.syncJobOf
import com.thekujie.pos.domain.*
import java.time.OffsetDateTime
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNotEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue
import org.json.JSONObject

private class Later { val q = ArrayDeque<() -> Unit>(); val run: (() -> Unit) -> Unit = { q.add(it) }; fun drain() { while (q.isNotEmpty()) q.removeFirst()() } }

private fun zorder(id: String, status: String, paid: Long = 0, payment: String = "unpaid", service: String = "dine_in", version: Long = 4) =
    QrisOrder(id, id, null, service, emptyList(), 0, 50000, paid, 50000 - paid, null, status, payment, "", version)

private class ZPay : PaymentRepository {
    val calls = mutableListOf<String>()
    var releaseFail: Exception? = null
    var verifyFail: Exception? = null
    var markFail: Exception? = null
    var partial = false
    override fun verifyQris(orderId: String, reference: String, amountRp: Long): QrisOrder { calls += "verify:$reference"; verifyFail?.let { throw it }; return if (partial) zorder(orderId, "awaiting_verification", amountRp) else zorder(orderId, "queued", 50000) }
    override fun markNotFound(orderId: String): QrisOrder { calls += "mark"; markFail?.let { throw it }; return zorder(orderId, "awaiting_verification", payment = "not_found") }
    override fun releaseReserve(orderId: String, expectedVersion: Long) { calls += "release:$expectedVersion"; releaseFail?.let { throw it } }
    override fun cancelNotFound(orderId: String, reason: String) = zorder(orderId, "cancelled", payment = "not_found").also { calls += "cancel" }
    override fun latePayment(orderId: String, reference: String, amountRp: Long): QrisOrder = error("unused")
    override fun linkDoublePayment(orderId: String, reference: String): QrisOrder = error("unused")
    override fun refunds(orderId: String) = emptyList<QrisRefund>()
    override fun completeRefund(refundId: String, method: String, reference: String): QrisRefund = error("unused")
    override fun addCorrection(orderId: String, reason: String, kind: String, amountRp: Long, itemLines: String): QrisOrder = error("unused")
}

private class ZOrders(var byStatus: Map<String, List<QrisOrder>>, var down: Boolean = false) : OrderRepository {
    override fun list(status: String): List<QrisOrder> { if (down) error("offline"); return byStatus[status].orEmpty() }
    override fun get(code: String): QrisOrder = error("unused")
}

private class ZWork(var fail: Boolean = false) : FulfillmentRepository {
    override fun queuedOrders(): List<WorkOrder> { if (fail) error("server lambat"); return emptyList() }
    override fun progress(orderId: String) = emptyList<WorkGroupProgress>()
    override fun recordProduction(orderId: String, groupId: String, quantity: Int, expectedVersion: Long) {}
    override fun recordDelivery(orderId: String, groupId: String, expectedVersion: Long) {}
    override fun recordIssue(orderId: String, note: String) {}
    override fun recordDispatch(orderId: String, groupId: String, reprint: Boolean) {}
    override fun recordEmergencyNote(noteId: String, originalOrderCode: String, items: String) {}
}

class QueueStressTest {
    private val paid = zorder("r1", "reserve_paid", 50000, "verified", "reserve")
    private val table = zorder("t1", "awaiting_verification")

    private fun queue(pay: ZPay = ZPay(), orders: ZOrders = ZOrders(mapOf("awaiting_verification" to listOf(table), "reserve_paid" to listOf(paid))), run: (() -> Unit) -> Unit = { it() }) =
        WorkQueueController(ZWork(), orders, pay, runner = run).also { it.refresh() }

    @Test fun releaseStaleVersion409KeepsPopupShowsServerTextThenRetrySucceeds() {
        val pay = ZPay().apply { releaseFail = VersionConflict("Versi pesanan berubah. Muat ulang.") }
        val c = queue(pay); c.openReserve(paid); c.releaseReserve()
        assertEquals("Versi pesanan berubah. Muat ulang.", c.state.formError); assertEquals(paid, c.state.reserve); assertFalse(c.state.busy)
        pay.releaseFail = null; c.releaseReserve()
        assertNull(c.state.reserve); assertEquals("Reserve dilepas dan nomor antrean diberikan.", c.state.message)
        assertEquals(listOf("release:4", "release:4"), pay.calls)
    }

    @Test fun releaseDoubleTapWhileSlowSendsOnce() {
        val later = Later(); val pay = ZPay(); val c = queue(pay, run = later.run); later.drain()
        c.openReserve(paid); c.releaseReserve(); c.releaseReserve(); c.releaseReserve()
        assertTrue(c.state.busy); later.drain()
        assertEquals(1, pay.calls.count { it.startsWith("release") })
    }

    @Test fun releaseAfterAlreadyReleasedElsewhereIsIdempotentOnRefresh() {
        val orders = ZOrders(mapOf("awaiting_verification" to emptyList(), "reserve_paid" to listOf(paid)))
        val pay = ZPay(); val c = queue(pay, orders)
        c.openReserve(paid); orders.byStatus = mapOf("awaiting_verification" to emptyList(), "reserve_paid" to emptyList())
        c.releaseReserve(); c.refresh(true)
        assertTrue(c.state.reserves.isEmpty()); assertNull(c.state.reserve)
    }

    @Test fun reserveColumnOrderPaidFirstEvenWithHundredsOfOrders() {
        val waiting = (1..300).map { zorder("w$it", "awaiting_verification", service = "reserve") }
        val paidMany = (1..200).map { zorder("p$it", "reserve_paid", 50000, "verified", "reserve") }
        val c = queue(orders = ZOrders(mapOf("awaiting_verification" to waiting, "reserve_paid" to paidMany)))
        assertEquals(500, c.state.reserves.size)
        assertTrue(c.state.reserves.take(200).all { it.orderStatus == "reserve_paid" }); assertTrue(c.state.reserves.drop(200).all { it.orderStatus != "reserve_paid" })
        repeat(1000) { c.page(1, true) }
        assertEquals(WorkQueueController.lastPage(500), c.state.reservePage); repeat(1000) { c.page(-1, true) }; assertEquals(0, c.state.reservePage)
    }

    @Test fun offlineOrSlowServerKeepsLastKnownLists() {
        val orders = ZOrders(mapOf("awaiting_verification" to listOf(table), "reserve_paid" to listOf(paid)))
        val c = queue(orders = orders)
        orders.down = true; c.refresh(true)
        assertEquals(listOf("t1"), c.state.incoming.map { it.id }); assertEquals(listOf("r1"), c.state.reserves.map { it.id })
    }

    @Test fun fulfillmentFailureShowsMessageOnceAndKeepsScreenLoaded() {
        val c = WorkQueueController(ZWork(fail = true), ZOrders(emptyMap()), ZPay())
        c.refresh(); c.refresh()
        assertTrue(c.state.loaded); assertEquals("server lambat", c.state.message)
    }

    @Test fun verifyDuplicateReference409ShowsServerTextAndAllowsFix() {
        val pay = ZPay().apply { verifyFail = SaleRejected("Referensi ini sudah dipakai pesanan lain.") }
        val c = queue(pay); c.openVerify(table)
        c.verify("DUP", 50000, true)
        assertEquals("Referensi ini sudah dipakai pesanan lain.", c.state.formError); assertEquals(table, c.state.verify); assertFalse(c.state.busy)
        pay.verifyFail = null; c.verify("NEW", 50000, true)
        assertNull(c.state.verify); assertTrue(c.state.message.startsWith("Pembayaran lunas"))
    }

    @Test fun verifyShortOrOverAmountKeepsPopupWhenPartial() {
        val pay = ZPay().apply { partial = true }; val c = queue(pay); c.openVerify(table)
        c.verify("R1", 20000, true)
        assertNotEquals(null, c.state.verify); assertEquals("Pembayaran sebagian dicatat · belum masuk antrean.", c.state.message)
    }

    @Test fun saveMissingKeepsOrderAndMarksOnce() {
        val pay = ZPay(); val c = queue(pay); c.openVerify(table); c.claimMissing()
        c.saveMissing(" "); assertEquals("Isi alasan / catatan pemeriksaan.", c.state.formError); assertTrue(pay.calls.isEmpty())
        c.saveMissing("Cek lagi nanti")
        assertEquals(listOf("mark"), pay.calls); assertNull(c.state.missing); assertEquals("Pembayaran ditandai belum ditemukan.", c.state.message)
        assertTrue(c.state.incoming.any { it.id == "t1" }, "order stays in the list")
    }

    @Test fun cancelStopsWhenMarkFailsAndNeverCancelsPaidOrder() {
        val pay = ZPay().apply { markFail = RuntimeException("offline") }; val c = queue(pay); c.openVerify(table); c.claimMissing()
        c.cancelMissing("uang tidak masuk")
        assertEquals("offline", c.state.formError); assertEquals(listOf("mark"), pay.calls); assertEquals(table, c.state.missing)
        val paidSome = queue(ZPay()); paidSome.openVerify(zorder("t2", "awaiting_verification", 1)); paidSome.claimMissing(); paidSome.cancelMissing("x")
        assertEquals("Sudah ada uang diterima. Hubungi admin sebelum membatalkan.", paidSome.state.formError)
    }

    @Test fun cancelDoubleTapWhileSlowCancelsOnce() {
        val later = Later(); val pay = ZPay(); val c = queue(pay, run = later.run); later.drain()
        c.openVerify(table); c.claimMissing(); c.cancelMissing("x"); c.cancelMissing("x"); later.drain()
        assertEquals(1, pay.calls.count { it == "cancel" })
    }
}

