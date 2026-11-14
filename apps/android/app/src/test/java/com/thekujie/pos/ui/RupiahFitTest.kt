package com.thekujie.pos.ui

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/** FitText (Detail sesi, Struk pratinjau) uses ImageSizing.fitSize: long rupiah shrinks to fit, never below 60%, short stays full. */
class RupiahFitTest {
    private fun width(text: String, perChar: Float) = text.length * perChar

    @Test fun longRupiahShrinksShortStays() {
        val base = 20f; val avail = 160f
        val short = "Rp12.000"; val long = "Rp1.234.567.890.123"
        assertEquals(base, ImageSizing.fitSize(base, avail, width(short, 11f)), 0f)
        val fit = ImageSizing.fitSize(base, avail, width(long, 11f))
        assertTrue(fit < base && fit >= base * 0.6f)
        assertTrue(width(long, 11f) * fit / base <= avail || fit == base * 0.6f)
    }

    @Test fun absurdAmountStopsAtSixtyPercent() = assertEquals(12f, ImageSizing.fitSize(20f, 50f, 900f), 0.001f)
}
