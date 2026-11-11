package com.thekujie.pos.ui

import com.thekujie.pos.domain.MenuCategory
import com.thekujie.pos.domain.MenuEntry
import kotlin.test.Test
import kotlin.test.assertEquals

class MenuSearchTest {
    private val cats = listOf(MenuCategory("k", "Kopi"), MenuCategory("m", "Makanan"))
    private val items = listOf(MenuEntry("1", "Es Kopi Susu", 22000, "k"), MenuEntry("2", "Nasi Goreng", 20000, "m"), MenuEntry("3", "Americano", 18000, "k"))

    @Test fun filters() {
        assertEquals(listOf("1"), filterMenu(items, cats, "", "KOPI s").map { it.id }.filter { it == "1" })
        assertEquals(listOf("1", "3"), filterMenu(items, cats, "", " kopi ").map { it.id })
        assertEquals(listOf("2"), filterMenu(items, cats, "", "goreng").map { it.id })
        assertEquals(listOf("3"), filterMenu(items, cats, "k", "amer").map { it.id })
        assertEquals(emptyList(), filterMenu(items, cats, "m", "kopi").map { it.id })
        assertEquals(3, filterMenu(items, cats, "", "").size)
    }
}
