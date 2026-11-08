package com.thekujie.pos.domain

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class TicketBuilderTest {
    private val bar = WorkItem("Es Kopi Susu", 2, "less sugar", listOf("Es Batu Banyak"), "bar")
    private fun order(table: String?, queue: Int?, vararg items: WorkItem) = WorkOrder("o1", "P-00001", queue, table, items.toList())

    @Test fun ticketShowsQueueNumberTableGroupAndItems() {
        val lines = TicketBuilder.kitchenTicket(order("Meja 3", 12, bar), "bar", reprint = false)
        assertEquals(listOf("ANTREAN 12", "MEJA Meja 3", "== bar ==", "2x Es Kopi Susu", "   catatan: less sugar", "   + Es Batu Banyak"), lines)
    }

    @Test fun reprintMarkedAndOtherGroupsFiltered() {
        val lines = TicketBuilder.kitchenTicket(order(null, null, bar, bar.copy(groupId = "kitchen")), "kitchen", reprint = true)
        assertTrue(lines.first().contains("CETAK ULANG"))
        assertEquals(1, lines.count { it == "2x Es Kopi Susu" })
        assertEquals("BAWA PULANG", lines[2])
    }
}
