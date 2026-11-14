package com.thekujie.pos.domain

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class PosRulesTest {
    private val up5000 = PosRules.Rounding("up", 5000)
    private val none = PosRules.Rounding("none", 0)

    @Test fun roundsOnceOnFinalTotal() {
        assertEquals(PosRules.Totals(46000, 4000, 50000), PosRules.round(46000, up5000))
        assertEquals(PosRules.Totals(45000, 0, 45000), PosRules.round(45000, up5000))
        assertEquals(PosRules.Totals(46000, -1000, 45000), PosRules.round(46000, PosRules.Rounding("down", 5000)))
        assertEquals(PosRules.Totals(46000, 0, 46000), PosRules.round(46000, none))
    }

    @Test fun changeRequiresSufficientTender() {
        assertEquals(500, PosRules.change(49500, 50000))
        assertNull(PosRules.change(50000, 49000))
        assertFalse(PosRules.tenderValid(50000, 49000))
        assertTrue(PosRules.tenderValid(50000, 50000))
    }

    @Test fun takeawayFeeOncePerOrder() {
        val lines = listOf(PosRules.CartLine("m1", "Es Kopi", 22000, 2))
        assertEquals(44000, PosRules.cartTotal(lines, takeaway = false, takeawayFeeRp = 2000))
        assertEquals(46000, PosRules.cartTotal(lines, takeaway = true, takeawayFeeRp = 2000))
    }

    @Test fun closingBarrierText() {
        assertTrue(PosRules.barrierText(0).contains("Closing bisa"))
        assertTrue(PosRules.barrierText(2).contains("2 pesanan"))
    }

    @Test fun quickAmountsDedupeAndCeil() {
        assertEquals(listOf(12000L, 20000L, 50000L, 100000L), PosRules.quickAmounts(12000L))
        assertEquals(listOf(40000L, 50000L, 100000L), PosRules.quickAmounts(40000L))
        assertEquals(listOf(100000L), PosRules.quickAmounts(100000L))
        assertEquals(listOf(0L), PosRules.quickAmounts(0L))
    }

    @Test fun `change is tendered minus due only when covered`() {
        assertEquals(28000L, PosRules.changeFor(50000, 22000)); assertEquals(0L, PosRules.changeFor(22000, 22000))
        assertEquals(null, PosRules.changeFor(10000, 22000)); assertEquals(null, PosRules.changeFor(0, 0))
    }
}
