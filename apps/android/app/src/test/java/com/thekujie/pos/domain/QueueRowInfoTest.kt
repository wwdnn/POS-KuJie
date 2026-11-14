package com.thekujie.pos.domain

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class QueueRowInfoTest {
    @Test fun `waiting minutes floor, clamp and unknown`() {
        assertEquals(0, QueueRules.waitMinutes(1_000, 59_000))
        assertEquals(7, QueueRules.waitMinutes(0L + 60_000, 60_000 + 7 * 60_000 + 59_999))
        assertEquals(0, QueueRules.waitMinutes(5_000_000, 1_000), "clock skew never negative")
        assertEquals(null, QueueRules.waitMinutes(0, 9_999_999))
        assertEquals(null, QueueRules.waitMinutes(null, 1))
    }

    @Test fun `waiting label`() {
        assertEquals("", QueueRules.waitLabel(null)); assertEquals("baru", QueueRules.waitLabel(0))
        assertEquals("12 mnt", QueueRules.waitLabel(12)); assertEquals("1 j 5 mnt", QueueRules.waitLabel(65)); assertEquals("5 hari", QueueRules.waitLabel(5 * 1440 + 4 * 60 + 9)); assertEquals("1 hari", QueueRules.waitLabel(1440)); assertEquals("23 j 59 mnt", QueueRules.waitLabel(1439))
        assertEquals("", QueueRules.moreLabel(1)); assertEquals("+2", QueueRules.moreLabel(3))
    }

    @Test fun `item summary and range label`() {
        assertEquals("1× Americano, 2× Roti", QueueRules.itemSummary(listOf(1 to "Americano", 2 to "Roti")))
        assertEquals("1–4 dari 9", QueueRules.rangeLabel(1, 4, 9)); assertEquals("", QueueRules.rangeLabel(1, 3, 3)); assertEquals("", QueueRules.rangeLabel(1, 1, 0))
    }

    @Test fun `range label uses the one total and zero pills dim`() {
        assertEquals("1–3 dari 10", QueueRules.rangeLabel(1, 3, 10)); assertEquals("", QueueRules.rangeLabel(1, 10, 10))
        assertTrue(QueueRules.dim(0)); assertTrue(QueueRules.dim(null)); assertFalse(QueueRules.dim(2))
    }

    @Test fun `review label shows count once known`() {
        assertEquals("Perlu diperiksa", reviewLabel(null)); assertEquals("Perlu diperiksa (0)", reviewLabel(0)); assertEquals("Perlu diperiksa (3)", reviewLabel(3))
    }
}
