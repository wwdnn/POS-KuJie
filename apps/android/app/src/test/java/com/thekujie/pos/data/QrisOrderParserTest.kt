package com.thekujie.pos.data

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
}
