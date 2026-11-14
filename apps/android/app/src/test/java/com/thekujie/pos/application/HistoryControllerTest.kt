package com.thekujie.pos.application

import com.thekujie.pos.domain.*
import java.time.OffsetDateTime
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

private fun tx(code: String, pending: Long = 0, done: Long = 0, status: String = "completed") =
    Transaction("id-$code", code, "Meja 02", 4, "dine_in", status, "cash", 55000, pending, done, OffsetDateTime.parse("2026-11-09T09:20:00+07:00"))

private class Hist : HistoryRepository {
    val calls = mutableListOf<String>()
    val all = listOf(tx("KJ-1"), tx("KJ-2", pending = 18000), tx("KJ-3", done = 5000))
    var fail = false
    override fun page(query: String, refundOnly: Boolean, cursor: String?): TransactionPage {
        calls += "page:$query:$refundOnly:$cursor"
        if (fail) error("offline")
        val rows = all.filter { it.code.contains(query) && (!refundOnly || it.refundPendingRp > 0) }
        return if (cursor == null && !refundOnly && query.isEmpty()) TransactionPage(rows.take(2), "c1") else TransactionPage(rows.drop(if (cursor == null) 0 else 2), null)
    }
    override fun order(code: String) = QrisOrder("id-$code", code, "Meja 02", "dine_in", emptyList(), 0, 55000, 55000, 0, 4)
    override fun refunds(orderId: String) = listOf(QrisRefund("r1", 18000, "Kentang habis", "pending_return", "", ""))
    override fun completeRefund(refundId: String, method: String, reference: String) { calls += "done:$refundId:$method:$reference" }
    override fun recordIssue(orderId: String, note: String): Boolean { calls += "issue:$orderId:$note"; return true }
    override fun corrections(orderId: String) = listOf(OrderCorrection("c1", "note", "salah ketik", 0)).takeIf { calls.any { it.startsWith("corr:") } }.orEmpty()
    override fun linkDoublePayment(orderId: String, reference: String, amountRp: Long) { calls += "double:$orderId:$reference:$amountRp" }
    override fun addCorrection(orderId: String, reason: String, kind: String, amountRp: Long) { calls += "corr:$orderId:$reason:$kind:$amountRp" }
}

class HistoryControllerTest {
    private fun controller(h: Hist = Hist()) = HistoryController(h).also { it.load() }

    @Test fun pagesByCursorAndCountsWaitingRefunds() {
        val c = controller()
        assertEquals(listOf("KJ-1", "KJ-2"), c.state.rows.map { it.code })
        assertEquals(1, c.state.pending)
        c.more()
        assertEquals(listOf("KJ-1", "KJ-2", "KJ-3"), c.state.rows.map { it.code })
        assertNull(c.state.nextCursor)
    }

    @Test fun searchAndFilterReloadFromServer() {
        val h = Hist(); val c = controller(h)
        c.search("KJ-3"); assertEquals(listOf("KJ-3"), c.state.rows.map { it.code })
        c.search(""); c.filter(true); assertEquals(listOf("KJ-2"), c.state.rows.map { it.code })
        assertEquals(1, c.state.pending)
    }

    @Test fun statusFollowsRefundThenOrder() {
        assertEquals("Refund menunggu", HistoryRules.status(tx("a", pending = 1)).label)
        assertEquals("Refund selesai", HistoryRules.status(tx("a", done = 1)).label)
        assertEquals("Selesai", HistoryRules.status(tx("a")).label)
        assertEquals("A-04", HistoryRules.queue(tx("a")))
        assertEquals("09.20", HistoryRules.time(tx("a")))
    }

    @Test fun detailLoadsOrderAndSettlesRefund() {
        val h = Hist(); val c = controller(h)
        c.open(c.state.rows[1])
        assertTrue(c.state.detail!!.loaded)
        c.completeRefund("qris", " ")
        assertEquals("Isi referensi transfer.", c.state.error)
        c.completeRefund("cash", "")
        assertTrue("done:r1:cash:" in h.calls)
        assertNull(c.state.detail)
        assertEquals(1, c.state.done)
    }

    @Test fun failedLoadKeepsPageUsable() {
        val h = Hist().also { it.fail = true }; val c = controller(h)
        assertTrue(c.state.loaded); assertEquals("offline", c.state.message)
    }

    @Test fun reportIssueNeedsNoteAndQueuesIt() {
        val h = Hist(); val c = controller(h)
        c.open(h.all[0]); c.reportIssue(" ")
        assertEquals("Isi catatan masalah.", c.state.error)
        c.reportIssue(" struk salah "); assertTrue("issue:id-KJ-1:struk salah" in h.calls); assertEquals(1, c.state.issueDone)
    }

    @Test fun printLabelAndReserveStatus() {
        assertEquals("Belum ada cetakan", HistoryRules.printLabel(emptyList(), "o1"))
        val job = PrintJob("j", "r", PrintJobKind.RECEIPT, emptyList(), null, "", PrintJobState.SUCCESS, reprint = true, createdAt = 0, updatedAt = 0, orderId = "o1")
        assertEquals("07.00 · CETAK ULANG · Berhasil", HistoryRules.printLabel(listOf(job), "o1"))
        assertEquals("Batal saat closing", HistoryRules.status(tx("R", status = "cancelled").copy(serviceType = "reserve")).label)
    }

    @Test fun doublePaymentNeedsReferenceAndAmountThenRereads() {
        val h = Hist(); val c = controller(h)
        c.open(c.state.rows[0])
        c.linkDouble(" ", 5000); assertEquals("Isi referensi dan nominal.", c.state.error)
        c.linkDouble("R9", 0); assertTrue(h.calls.none { it.startsWith("double:") })
        c.linkDouble(" R9 ", 5000)
        assertTrue("double:id-KJ-1:R9:5000" in h.calls)
        assertEquals(1, c.state.actionDone)
        assertTrue(c.state.detail!!.loaded)
    }

    @Test fun correctionIsAdminOnlyWithReasonAndAmountForPricedKinds() {
        val h = Hist(); val c = controller(h)
        c.open(c.state.rows[0])
        c.correct("alasan", "note", 0, admin = false); assertTrue(h.calls.none { it.startsWith("corr:") })
        c.correct(" ", "note", 0, admin = true); assertEquals("Isi alasan koreksi.", c.state.error)
        c.correct("habis", "item_replacement_cheaper", 0, admin = true); assertEquals("Isi nominal selisih.", c.state.error)
        c.correct("habis", "item_replacement_cheaper", 3000, admin = true)
        assertTrue("corr:id-KJ-1:habis:item_replacement_cheaper:3000" in h.calls)
        assertEquals("salah ketik", c.state.detail!!.corrections.single().reason)
        c.correct("catatan", "note", 900, admin = true)
        assertTrue("corr:id-KJ-1:catatan:note:0" in h.calls)
    }
}
