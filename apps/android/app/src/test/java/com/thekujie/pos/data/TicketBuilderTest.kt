package com.thekujie.pos.data

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue
import org.json.JSONArray

class TicketBuilderTest {
    private fun items(): JSONArray = JSONArray(
        """
        [{"item_id":"i1","menu_id":"m1","name":"Es Kopi Susu","work_group_id":"bar",
          "quantity":2,"notes":"less sugar","options":[{"name":"Es Batu Banyak","price_rp":0}],
          "unit_price_rp":22000,"line_total_rp":44000}]
        """.trimIndent()
    )

    @Test fun ticketShowsQueueNumberTableGroupAndItems() {
        val lines = TicketBuilder.kitchenTicket("P-00001", 12, "Meja 3", "bar", items().toString(), reprint = false)
        assertEquals("ANTREAN 12", lines[0])
        assertEquals("MEJA Meja 3", lines[1])
        assertEquals("== bar ==", lines[2])
        assertEquals("2x Es Kopi Susu", lines[3])
        assertEquals("   catatan: less sugar", lines[4])
        assertEquals("   + Es Batu Banyak", lines[5])
    }

    @Test fun reprintMarkedAndOtherGroupsFiltered() {
        val mixed = JSONArray()
        mixed.put(items().getJSONObject(0))
        val other = items().getJSONObject(0)
        other.put("work_group_id", "kitchen")
        mixed.put(other)
        val lines = TicketBuilder.kitchenTicket("P-00002", null, null, "kitchen", mixed.toString(), reprint = true)
        assertTrue(lines.first().contains("CETAK ULANG"))
        assertEquals(1, lines.count { it == "2x Es Kopi Susu" })
        assertEquals("BAWA PULANG", lines[1])
    }
}
