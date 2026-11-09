package com.thekujie.pos.domain

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class ClosingRulesTest {
    @Test fun countRules() {
        assertEquals("Isi hasil hitung fisik, termasuk Rp0 jika kosong.", ClosingRules.validateCount("", 100, ""))
        assertEquals("Isi alasan selisih kas.", ClosingRules.validateCount("90", 100, " "))
        assertNull(ClosingRules.validateCount("0", 0, ""))
        assertNull(ClosingRules.validateCount("90.000", 90000, ""))
    }

    @Test fun finalRulesOrder() {
        assertEquals("Tangani pesanan aktif sebelum closing.", ClosingRules.validateFinal("100", 100, "", 1, false))
        assertEquals("Hitung tersimpan. Closing menunggu catatan kertas, koneksi, dan sinkronisasi.", ClosingRules.validateFinal("100", 100, "", 0, false))
        assertNull(ClosingRules.validateFinal("100", 100, "", 0, true))
    }

    @Test fun deltaText() {
        val m = { n: Long -> "Rp$n" }
        assertEquals("Sesuai", ClosingRules.delta(0, m)); assertEquals("+ Rp5", ClosingRules.delta(5, m)); assertEquals("\u2212 Rp5", ClosingRules.delta(-5, m))
    }
}
