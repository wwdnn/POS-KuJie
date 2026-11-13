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

class TicketTemplateTest {
    private val bar = WorkItem("Kopi", 1, "", emptyList(), "bar")
    private val order = WorkOrder("o1", "P-1", 3, "5", listOf(bar))

    @Test fun customTitleAndFooterPrint() {
        val lines = TicketBuilder.kitchenTicket(order, "bar", false, TicketTemplate("bar", "BAR DEPAN", "Cepat ya", 2))
        assertEquals(listOf("ANTREAN 3", "MEJA 5", "== BAR DEPAN ==", "1x Kopi", "Cepat ya"), lines)
    }

    @Test fun nullTemplateKeepsGroupIdHeaderAndNoFooter() {
        assertEquals(listOf("ANTREAN 3", "MEJA 5", "== bar ==", "1x Kopi"), TicketBuilder.kitchenTicket(order, "bar", false, null))
    }

    @Test fun longTitleWrapsAndControlIsStripped() {
        val lines = TicketBuilder.kitchenTicket(order, "bar", false, TicketTemplate("bar", "A\u001BB".repeat(20), "x\u001Dy".repeat(40), 1))
        assertTrue(lines.all { TextRules.length(it) <= TicketBuilder.WIDTH && it.none(Char::isISOControl) })
        assertTrue(lines.size > 5)
    }

    @Test fun previewUsesSameRenderer() {
        val t = TicketTemplate("bar", "T", "F", 1)
        assertEquals("== T ==", TicketBuilder.previewKitchen("bar", t)[2])
        assertEquals("F", TicketBuilder.previewKitchen("bar", t).last())
    }

    @Test fun validation() {
        assertEquals(null, TicketRules.error("Bar", ""))
        assertTrue(TicketRules.error("", "") != null)
        assertTrue(TicketRules.error("a".repeat(41), "") != null)
        assertEquals(null, TicketRules.error("a".repeat(40), "b".repeat(100)))
        assertTrue(TicketRules.error("Bar", "b".repeat(101)) != null)
        assertTrue(TicketRules.error("B\u0007r", "") != null)
        assertTrue(TicketRules.error("Bar", "x\u200Dy") != null)
        assertEquals(null, TicketRules.error("😀".repeat(40), ""))
    }
}
