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
        assertEquals("A-03", entry.code)
        assertEquals("Sedang dibuat", entry.statusLabel)
    }

    @Test fun `ready group labels the row and offline falls back to zero progress`() {
        val entry = QueueRules.entry(order, listOf(WorkGroupProgress("o1", "", 3, "bar", "bar", 1, 1, 0, 2)))
        assertTrue(entry.ready)
        assertEquals("Bar siap diantar", entry.statusLabel)
        assertEquals(0, QueueRules.entry(order, emptyList()).groups.sumOf { it.made })
    }
}
