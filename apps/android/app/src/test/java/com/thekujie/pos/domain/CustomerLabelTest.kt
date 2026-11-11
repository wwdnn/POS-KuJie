package com.thekujie.pos.domain

import com.thekujie.pos.data.QrisOrderParser
import kotlin.test.Test
import kotlin.test.assertEquals
import org.json.JSONObject

class CustomerLabelTest {
    private val order = """{"order_id":"o1","order_code":"P-1","service_type":"takeaway","items":[],"total_due_rp":0,"paid_rp":0,"remaining_due_rp":0,"queue_number":3,"customer_label":"Budi"}"""

    @Test fun parserReadsLabelAndLegacyDefaultsEmpty() {
        assertEquals("Budi", QrisOrderParser.order(JSONObject(order)).customerLabel)
        assertEquals("", QrisOrderParser.order(JSONObject(order.replace(""","customer_label":"Budi"""", ""))).customerLabel)
    }

    @Test fun displayNamePrefersTableThenLabelThenCode() {
        val base = QrisOrder("o", "P-1", null, "takeaway", emptyList(), 0, 0, 0, 0, null)
        assertEquals("P-1", base.displayName)
        assertEquals("Budi", base.copy(customerLabel = "Budi").displayName)
        assertEquals("Meja 4", base.copy(tableName = "4", customerLabel = "Budi").displayName)
    }

    @Test fun ticketAndReceiptShowLabel() {
        val dine = QrisOrder("o", "P-1", null, "dine_in", emptyList(), 0, 0, 0, 0, 2, customerLabel = "12")
        val take = dine.copy(serviceType = "takeaway", customerLabel = "Budi")
        assertEquals(true, TicketBuilder.receipt(dine, "", false).contains("MEJA 12"))
        assertEquals(true, TicketBuilder.receipt(take, "", false).containsAll(listOf("BAWA PULANG", "A/N Budi")))
        val work = WorkOrder("o", "P-1", 2, null, listOf(WorkItem("Kopi", 1, "", emptyList(), "bar")), "takeaway", "Budi")
        assertEquals(true, TicketBuilder.kitchenTicket(work, "bar", false).contains("A/N Budi"))
    }

    @Test fun queueEntryPlaceUsesLabel() {
        val w = WorkOrder("o", "P-1", 2, null, emptyList(), "takeaway", "Budi")
        assertEquals("Budi", QueueEntry(w, emptyList()).place)
    }
}
