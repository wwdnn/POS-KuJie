package com.thekujie.pos.domain

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class QueueRulesTest {
    private val order = WorkOrder("o1", "KJ-1", 3, "Meja 4", listOf(
        WorkItem("Nasi", 2, "", emptyList(), "dapur"), WorkItem("Mie", 1, "pedas", emptyList(), "dapur"), WorkItem("Teh", 1, "", emptyList(), "bar")))

    @Test fun `group progress fills items in order and total matches server`() {
        val entry = QueueRules.entry(order, listOf(WorkGroupProgress("o1", "", 3, "dapur", "dapur", 3, 2, 0, 4)))
        val dapur = entry.groups.first()
        assertEquals(listOf(2, 0), dapur.items.map { it.made })
        assertEquals("Dapur", dapur.name)
        assertEquals(listOf("dapur", "bar"), entry.groups.map { it.progress.groupId })
        assertEquals("3", entry.code)
        assertEquals("Sedang dibuat", entry.statusLabel)
    }

    @Test fun `ready group labels the row and offline falls back to zero progress`() {
        val entry = QueueRules.entry(order, listOf(WorkGroupProgress("o1", "", 3, "bar", "bar", 1, 1, 0, 2)))
        assertTrue(entry.ready)
        assertEquals("Bar siap diantar", entry.statusLabel)
        assertEquals(0, QueueRules.entry(order, emptyList()).groups.sumOf { it.made })
    }
}

class QueueBumpTest {
    @org.junit.Test fun bumpFillsItemsInOrderAndCapsAtTotal() {
        val order = WorkOrder("o", "P-1", 1, null, listOf(WorkItem("A", 1, "", emptyList(), "bar"), WorkItem("B", 2, "", emptyList(), "bar")), "dine_in")
        val e = QueueRules.entry(order, emptyList())
        val b = QueueRules.bump(listOf(e), "o", "bar", 2)[0].groups[0]
        org.junit.Assert.assertEquals(listOf(1, 1), b.items.map { it.made })
        org.junit.Assert.assertEquals(3, QueueRules.bump(listOf(e), "o", "bar", 9)[0].groups[0].progress.producedQty)
    }
}
