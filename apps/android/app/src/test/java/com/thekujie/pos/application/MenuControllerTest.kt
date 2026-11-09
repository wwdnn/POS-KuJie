package com.thekujie.pos.application

import com.thekujie.pos.domain.*
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

private fun entry(id: String, name: String, cat: String, ok: Boolean = true) = MenuEntry(id, name, 10000, cat, "", emptyList(), ok, "bar", 1)

private class MenuCatalogs(var sent: Boolean = true) : CatalogRepository {
    val items = listOf("a" to "Kopi A", "b" to "Kopi B", "c" to "Nasi", "d" to "Teh", "e" to "Roti").mapIndexed { i, (id, n) -> entry(id, n, if (i < 2) "k" else "m", id != "b") }
    val calls = mutableListOf<String>()
    override fun catalog() = Catalog(listOf(MenuCategory("k", "Kopi"), MenuCategory("m", "Makanan")), items, emptyList())
    override fun settings() = PosSettings("up", 1000, 2000)
    override fun setAvailable(entry: MenuEntry, available: Boolean): Boolean { calls += "${entry.id}:$available:${entry.version}"; return sent }
}

private class MenuSync(val waiting: Int = 0) : SyncRepository { override fun pull() = 0; override fun push() {}; override fun pendingCount() = waiting }

class MenuControllerTest {
    private fun controller(c: MenuCatalogs) = MenuController(c, MenuSync(if (c.sent) 0 else 1), true).also { it.load() }

    @Test fun filtersCategoriesSearchAndPages() {
        val m = controller(MenuCatalogs())
        assertEquals(MenuCounts(5, 1, 0), m.state.counts)
        assertEquals(4, m.state.shown.size); assertEquals(2, m.state.pages)
        m.page(1); assertEquals(1, m.state.shown.size)
        m.filter(MenuFilter.SOLD); assertEquals(listOf("Kopi B"), m.state.shown.map { it.name }); assertEquals(0, m.state.page)
        m.filter(MenuFilter.ACTIVE); m.category("k"); assertEquals(2, m.state.visible.size)
        m.search("a"); assertEquals(listOf("Kopi A"), m.state.visible.map { it.name })
        m.filter(MenuFilter.INACTIVE); assertTrue(m.state.visible.isEmpty())
    }

    @Test fun toggleShowsAtOnceAndSendsExpectedVersion() {
        val c = MenuCatalogs(); val m = controller(c)
        m.toggle(c.items[0])
        assertEquals(listOf("a:false:1"), c.calls)
    }

    @Test fun toggleKeepsPendingLabelWhenNotSent() {
        val c = MenuCatalogs(sent = false); val m = controller(c)
        m.toggle(c.items[0])
        assertEquals(false, MenuRules.available(c.items[0], m.state.pending))
        assertEquals(2, m.state.counts.sold)
        assertTrue(m.state.message.isNotEmpty())
    }
}
