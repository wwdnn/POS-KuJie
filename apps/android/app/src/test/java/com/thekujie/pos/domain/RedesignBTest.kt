package com.thekujie.pos.domain

import com.thekujie.pos.ui.PosToast
import kotlin.test.Test
import kotlin.test.assertEquals

class RedesignBTest {
    private fun entry(id: String, cat: String, order: Int) = MenuEntry(id, id, 1000, cat, displayOrder = order)
    private val items = listOf(entry("a", "k", 1), entry("b", "k", 4), entry("c", "m", 9))

    @Test fun newMenuGoesLastInItsCategory() {
        val d = MenuAdminRules.blankMenu("n", 0).copy(categoryId = "k")
        assertEquals(5, MenuAdminRules.withAutoOrder(d, items).displayOrder)
        assertEquals(1, MenuAdminRules.withAutoOrder(d.copy(categoryId = "x"), items).displayOrder)
    }

    @Test fun existingMenuKeepsItsOrder() {
        val d = MenuAdminRules.menuOf(items[0])
        assertEquals(1, MenuAdminRules.withAutoOrder(d, items).displayOrder)
    }

    @Test fun toastKinds() {
        assertEquals(PosToast.Kind.SUCCESS, PosToast.kindOf("Menu disimpan."))
        assertEquals(PosToast.Kind.ERROR, PosToast.kindOf("Keranjang masih kosong."))
        assertEquals(PosToast.Kind.WARNING, PosToast.kindOf("Menu tidak tersedia untuk pesanan baru."))
    }
}
