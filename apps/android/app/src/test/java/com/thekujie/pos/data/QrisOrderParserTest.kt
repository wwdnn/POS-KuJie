package com.thekujie.pos.data

import com.thekujie.pos.domain.QrisOrder
import kotlin.test.Test
import kotlin.test.assertEquals
import org.json.JSONObject

class QrisOrderParserTest {
    private fun order(remaining: Long, paid: Long, queue: Int? = null): String = """
        {"order_id":"id-1","order_code":"P-00001","table":{"table_id":"t-1","name":"Meja 1","code":"M1"},
        "service_type":"dine_in","items":[{"item_id":"i-1","name":"Kopi","quantity":2,"notes":"panas",
        "options":[{"name":"Susu","price_rp":2000}],"unit_price_rp":12000,"line_total_rp":24000}],
        "takeaway_fee_rp":0,"total_due_rp":24000,"paid_rp":$paid,"remaining_due_rp":$remaining,
        "queue_number":${queue ?: "null"}}
    """.trimIndent()

    @Test
    fun nullItemsIsEmptyList() {
        assertEquals(0, QrisOrderParser.list(JSONObject("""{"data":{"items":null}}""")).size)
        val noLines = """{"order_id":"i","order_code":"P-1","service_type":"dine_in","items":null,"total_due_rp":0,"paid_rp":0,"remaining_due_rp":0}"""
        assertEquals(0, QrisOrderParser.order(JSONObject(noLines)).items.size)
    }

    @Test
    fun createdAtParsesToEpochOrZero() {
        val iso = order(0, 24000).replace("\"service_type\"", "\"created_at\":\"2026-11-14T09:00:00.5Z\",\"service_type\"")
        assertEquals(1_794_646_800_500L, QrisOrderParser.order(JSONObject(iso)).createdAt)
        assertEquals(0L, QrisOrderParser.order(JSONObject(order(0, 24000))).createdAt)
    }

    @Test
    fun parsesAwaitingOrders() {
        val orders = QrisOrderParser.list(JSONObject("""{"data":{"items":[${order(24000, 0)}]}}"""))
        assertEquals("P-00001", orders.single().code)
        assertEquals("Meja 1", orders.single().tableName)
        assertEquals("Kopi", orders.single().items.single().name)
    }

    @Test
    fun parsesTwoPartialVerificationStages() {
        val first = QrisOrderParser.verified(JSONObject("""{"data":{"order":${order(14000, 10000)}}}"""))
        val second = QrisOrderParser.verified(JSONObject("""{"data":{"order":${order(0, 24000, 7)}}}"""))
        assertEquals(14000, first.remainingDueRp)
        assertEquals(null, first.queueNumber)
        assertEquals(0, second.remainingDueRp)
        assertEquals(7, second.queueNumber)
    }

    @Test
    fun parsesNotFoundThenCancellation() {
        val notFound = QrisOrderParser.updated(JSONObject("""{"data":${order(24000, 0).dropLast(1)},"order_status":"awaiting_verification","payment_status":"not_found"}}"""))
        val cancelled = QrisOrderParser.updated(JSONObject("""{"data":${order(24000, 0).dropLast(1)},"order_status":"cancelled","payment_status":"not_found","cancel_reason":"Tidak ada mutasi"}}"""))
        assertEquals("not_found", notFound.paymentStatus)
        assertEquals("cancelled", cancelled.orderStatus)
        assertEquals("Tidak ada mutasi", cancelled.cancelReason)
    }

    @Test
    fun parsesLateAndDoublePaymentResponses() {
        val late = QrisOrderParser.verified(JSONObject("""{"data":{"order":${order(0, 24000, 8)},"refunds":[]}}"""))
        val linked = QrisOrderParser.verified(JSONObject("""{"data":{"order":${order(0, 24000, 8)},"refunds":[{"refund_id":"r-1","amount_rp":24000,"reason":"double_payment","status":"pending_return"}]}}"""))
        assertEquals(8, late.queueNumber)
        assertEquals(24000, linked.paidRp)
        assertEquals(8, linked.queueNumber)
    }

    @Test
    fun parsesRefundListAndCompletion() {
        val refund = """{"refund_id":"r-1","amount_rp":24000,"reason":"double_payment","status":"pending_return"}"""
        val items = QrisRefundParser.list(JSONObject("""{"data":{"items":[$refund]}}"""))
        val completed = QrisRefundParser.completed(JSONObject("""{"data":{"refund_id":"r-1","amount_rp":24000,"reason":"double_payment","status":"done","done_method":"tunai","done_ref":"STRUK-9"}}"""))
        assertEquals("pending_return", items.single().status)
        assertEquals("done", completed.status)
        assertEquals("tunai", completed.doneMethod)
    }
}
